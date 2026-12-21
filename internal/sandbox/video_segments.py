"""Frame-exact segments and ordered remux. Concatenation never re-encodes audio."""


def stream_timing(path, original):
    args = ["ffprobe", *common, *(mov if original else []), "-select_streams", "v:0",
            "-show_entries", "frame=best_effort_timestamp", "-of", "csv=p=0", str(path)]
    timestamps = []
    with subprocess.Popen(args, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL) as probe_process:
        for line in probe_process.stdout:
            item = line.strip().split(b",", 1)[0]
            if item:
                timestamps.append(int(item))
            if len(timestamps) > 36000:
                probe_process.kill()
                raise ValueError("frame cap")
        require(probe_process.wait() == 0)
    return timestamps


def check_cfr(path, video, rate, count, original=False):
    base_time = Fraction(video["time_base"])
    points = stream_timing(path, original)
    require(len(points) == count)
    # Container timescales round timestamps. Keep the origin and cadence to
    # within one tick and require strictly increasing presentation timestamps.
    require(all(abs(t*base_time - Fraction(i, 1)/rate) <= base_time
                for i, t in enumerate(points)))
    require(all(a < b for a, b in zip(points, points[1:])))
    require(abs(Fraction(video["duration"]) - count/rate) <= base_time)


def run_media(args):
    subprocess.run([*base, *args], check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def distributed(shard):
    index, count = shard["index"], shard["count"]
    require(kind in ("resize", "compress") and 2 <= count <= 8 and 0 <= index <= count)
    progress(1)
    videos, sounds, fmt = probe(source, True)
    v = videos[0]
    total = int(v["nb_read_frames"])
    rate = Fraction(v["avg_frame_rate"])
    duration = round(float(fmt["duration"]) * 1000)
    require(count <= total <= 36000 and 0 < duration <= 600000)
    require(rate.numerator <= 120000 and rate.denominator <= 1001)
    check_cfr(source, v, rate, total, True)
    decode(source, True)
    width = op.get("width", v["width"])
    height = op.get("height", v["height"])
    progress(12)
    first = total*index//count if index < count else 0
    frames = total*(index+1)//count-first if index < count else total
    if index < count:
        cut = f"trim=start_frame={first}:end_frame={first+frames},setpts=PTS-STARTPTS"
        filters = f"{cut},scale={width}:{height}:flags=lanczos,setsar=1"
        run_media([*common, *mov, "-noautorotate", "-i", source, "-map", "0:v:0", "-an",
                   "-map_metadata", "-1", "-map_chapters", "-1", "-vf", filters,
                   "-fps_mode", "cfr", "-r", str(rate), "-frames:v", str(frames),
                   "-c:v", "libx264", "-preset", "veryfast", "-crf", str(op.get("crf", 23)),
                   "-pix_fmt", "yuv420p", "-bf", "0", "-threads", "1",
                   "-video_track_timescale", str(rate.numerator), "-fs", str(limit), "-n", str(target)])
    else:
        # Use safe generated relative filenames. The mounts contain only
        # fenced predecessor MP4s staged by the worker. Link them into the
        # private scratch directory so the safe concat demuxer can open them.
        listing = root / "segments.ffconcat"
        used = 0
        with listing.open("x", encoding="ascii") as manifest:
            manifest.write("ffconcat version 1.0\n")
            for i in range(count):
                filename = f"segment-{i:02d}.mp4"
                segment = Path("/segments") / filename
                used += segment.stat().st_size
                require(used <= 64 << 20)
                part, audio, _ = probe(segment, True)
                expected = total*(i+1)//count - total*i//count
                require(not audio and len(part)==1 and part[0]["codec_name"]=="h264")
                require((part[0]["width"],part[0]["height"],part[0]["pix_fmt"])==(width,height,"yuv420p"))
                require(Fraction(part[0]["time_base"])==Fraction(1,rate.numerator))
                check_cfr(segment,part[0],rate,expected,True)
                # Link targets are controller-selected bind mounts. FFmpeg's
                # concat file is generated here and never reads user paths.
                (root / filename).symlink_to(segment)
                manifest.write(f"file {filename}\n")
                # Use cumulative microsecond boundaries to avoid drift.
                micros = round(total*(i+1)//count / rate * 1000000)
                start = round((total*i//count) / rate * 1000000)
                manifest.write(f"duration {(micros-start)/1e6:.6f}\n")
        run_media([*common, "-f", "concat", "-safe", "1", "-i", str(listing),
                   *common, *mov, "-i", source, "-map", "0:v:0", "-map", "1:a:0?",
                   "-map_metadata", "-1", "-map_chapters", "-1", "-c", "copy",
                   "-video_track_timescale", str(rate.numerator), "-fs", str(limit), "-n", str(target)])
    progress(90)
    out,audio,_ = probe(target, True)
    require(len(out)==1 and out[0]["codec_name"]=="h264" and (out[0]["width"],out[0]["height"])==(width,height))
    check_cfr(target,out[0],rate,frames,True)
    require(bool(audio)==(index==count and bool(sounds)))
    if audio:
        require(audio[0]["codec_name"]=="aac")
        # The input audio is stream-copied once. Allow only timestamp
        # rounding at the MP4 movie timescale.
        for field in ("start_time","duration"):
            require(abs(Fraction(audio[0][field])-Fraction(sounds[0][field])) <= Fraction(1,1000))
    decode(target,True)
    size = target.stat().st_size
    require(16 <= size < limit)
    with target.open("rb") as content:
        digest = hashlib.file_digest(content,"sha256").hexdigest()
        content.seek(0)
        progress(95)
        report = dict(adapter="grid.video.v1", approval_sha256=request["approval"], operation=op,
                      name=target.name, size_bytes=size, sha256=digest, input_duration_ms=duration,
                      width=width, height=height, frames=frames, has_audio=bool(audio),
                      segment=dict(index=index,count=count,first_frame=first,total_frames=total,
                                   rate_num=rate.numerator,rate_den=rate.denominator,source_codec=v["codec_name"]))
        print(json.dumps(report,separators=(",",":")),flush=True)
        shutil.copyfileobj(content,sys.stdout.buffer,65536)


try:
    shard = request.get("shard")
    if shard is None:
        process()
    else:
        distributed(shard)
except (ValueError, KeyError, OSError, OverflowError, subprocess.SubprocessError, ZeroDivisionError):
    print("INVALID", flush=True)
    sys.exit(1)
