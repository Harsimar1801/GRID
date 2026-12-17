"""Fixed CPU-only media pipeline. Runs only inside the approved container."""
import hashlib
import json
import shutil
import subprocess
import sys
import zipfile
from fractions import Fraction
from pathlib import Path

request = json.loads(sys.argv[1])
op = request["operation"]
kind = op["kind"]
source = "/input/source.mp4"
root = Path("/media-work")
target = root / request["name"]
limit = 64 << 20
common = ["-v", "error", "-max_alloc", "67108864", "-protocol_whitelist", "file",
          "-threads", "1"]
mov = ["-f", "mov", "-enable_drefs", "0", "-use_absolute_path", "0"]
base = ["ffmpeg", "-nostdin", "-xerror", "-filter_threads", "1", "-filter_complex_threads", "1"]
last = 0


def require(test):
    if not test:
        raise ValueError("media validation")


def progress(value):
    global last
    grid_usage()
    if value > last:
        print("P", value, flush=True)
        last = value


def probe(path, original=False):
    args = ["ffprobe", *common, *(mov if original else []), "-count_frames",
            "-show_entries", "format=duration,format_name:stream=codec_type,codec_name,width,height,avg_frame_rate,nb_read_frames,channels,nb_frames:stream_disposition=attached_pic",
            "-of", "json", str(path)]
    info = json.loads(subprocess.check_output(args, stderr=subprocess.DEVNULL))
    streams = info["streams"]
    videos = [s for s in streams if s["codec_type"] == "video"]
    sounds = [s for s in streams if s["codec_type"] == "audio"]
    require(len(videos) <= 1 and len(sounds) <= 1 and len(streams) == len(videos) + len(sounds))
    if videos:
        v = videos[0]
        require(not v["disposition"]["attached_pic"])
        w, h = v["width"], v["height"]
        require(2 <= w <= 1920 and 2 <= h <= 1920 and w*h <= 2073600 and not (w%2 or h%2))
        require(1 <= int(v["nb_read_frames"]) <= 36000)
    if sounds:
        require(1 <= sounds[0]["channels"] <= 2 and int(sounds[0]["nb_read_frames"]) > 0)
    if original:
        require(videos and v["codec_name"] in ("h264", "mpeg4"))
        require(0 < Fraction(v["avg_frame_rate"]) <= 60)
        require(not sounds or sounds[0]["codec_name"] == "aac")
        require(int(v.get("nb_frames", v["nb_read_frames"])) == int(v["nb_read_frames"]))
    return videos, sounds, info["format"]


def decode(path, original=False):
    subprocess.run([*base, *common, *(mov if original else []), "-i", str(path),
                    "-map", "0:v?", "-map", "0:a?", "-f", "null", "-"],
                   check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def process():
    progress(1)
    videos, sounds, meta = probe(source, True)
    duration = round(float(meta["duration"]) * 1000)
    require(0 < duration <= 600000)
    original = videos[0]
    frames = int(original["nb_read_frames"])
    width, height = original["width"], original["height"]
    # Validate even unselected tracks and frames past an extraction point.
    decode(source, True)
    progress(10)
    cmd = [*base, "-nostats", "-stats_period", "0.5", "-progress", "pipe:1",
           *common, *mov, "-noautorotate", "-i", source, "-map_metadata", "-1",
           "-map_chapters", "-1", "-sn", "-dn"]
    path = target
    if kind == "audio":
        require(sounds)
        cmd += ["-map", "0:a:0", "-vn", "-c:a", "aac", "-b:a", "128k"]
    elif kind in ("thumbnail", "frames"):
        cmd += ["-map", "0:v:0", "-an", "-c:v", "png"]
        if kind == "thumbnail":
            require(op.get("at_ms", 0) < duration)
            cmd += ["-ss", str(op.get("at_ms", 0) / 1000), "-frames:v", "1", "-update", "1"]
        else:
            step, count = op["every_n_frames"], op["count"]
            require((count - 1)*step < frames)
            cmd += ["-vf", f"select=not(mod(n\\,{step}))", "-fps_mode", "vfr", "-frames:v", str(count)]
            path = root / "frame-%04d.png"
    else:
        cmd += ["-map", "0:v:0", "-map", "0:a:0?", "-fps_mode", "passthrough"]
        if kind == "resize":
            width, height = op["width"], op["height"]
            cmd += ["-vf", f"scale={width}:{height}:flags=lanczos,setsar=1"]
        if op.get("format") == "webm":
            cmd += ["-c:v", "libvpx-vp9", "-deadline", "good", "-cpu-used", "4",
                    "-crf", "32", "-b:v", "0", "-c:a", "libopus"]
        else:
            cmd += ["-c:v", "libx264", "-preset", "veryfast", "-crf", str(op.get("crf", 23)),
                    "-pix_fmt", "yuv420p", "-c:a", "aac"]
    cmd += ["-threads", "1", "-n", str(path)]
    with subprocess.Popen(cmd, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL) as tool:
        for line in tool.stdout:
            if line.startswith(b"out_time_us="):
                value = line.split(b"=")[1].strip()
                if value.isdigit():
                    progress(10 + min(79, int(value)*80//(duration*1000)))
        require(tool.wait() == 0)
    progress(90)
    has_audio = False
    if kind == "frames":
        frames = op["count"]
        with zipfile.ZipFile(target, "x", compression=zipfile.ZIP_STORED) as archive:
            for index in range(1, frames + 1):
                frame = root / f"frame-{index:04d}.png"
                require(frame.stat().st_size <= limit)
                decode(frame)
                archive.writestr(zipfile.ZipInfo(frame.name), frame.read_bytes())
                frame.unlink()
    else:
        require(0 < target.stat().st_size <= limit)
        out, audio, fmt = probe(target)
        has_audio = bool(audio)
        if kind == "audio":
            require(not out and has_audio and audio[0]["codec_name"] == "aac")
            width, height, frames = 0, 0, 0
        else:
            if kind == "thumbnail":
                frames = 1
            expected = "png" if kind == "thumbnail" else "vp9" if op.get("format") == "webm" else "h264"
            require(out and out[0]["codec_name"] == expected and int(out[0]["nb_read_frames"]) == frames)
            require((out[0]["width"], out[0]["height"]) == (width, height))
            require(has_audio == (bool(sounds) and kind != "thumbnail"))
        decode(target)
    size = target.stat().st_size
    require(16 <= size <= limit)
    with target.open("rb") as content:
        digest = hashlib.file_digest(content, "sha256").hexdigest()
        content.seek(0)
        progress(95)
        report = dict(adapter="grid.video.v1", approval_sha256=request["approval"], operation=op,
                      name=target.name, size_bytes=size, sha256=digest, input_duration_ms=duration,
                      width=width, height=height, frames=frames, has_audio=has_audio)
        print(json.dumps(report, separators=(",", ":")), flush=True)
        shutil.copyfileobj(content, sys.stdout.buffer, 65536)


try:
    process()
except (ValueError, KeyError, OSError, OverflowError, subprocess.SubprocessError, ZeroDivisionError):
    print("INVALID", flush=True)
    sys.exit(1)
