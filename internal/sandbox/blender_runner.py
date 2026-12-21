"""Invoke Blender with the compiled scene and return only bounded frame bytes."""
import subprocess
import sys
import zipfile
from pathlib import Path

script, start, end, width, height, samples, device, mode = sys.argv[1:]
subprocess.run(["blender", "--background", "--factory-startup", "--disable-autoexec",
                "--threads", "1", "--python-exit-code", "1", "--python-expr", script,
                "--", start, end, width, height, samples, device, mode],
               check=True, stdin=subprocess.DEVNULL, stdout=sys.stderr)
with zipfile.ZipFile("/output/frames.zip", "x", compression=zipfile.ZIP_STORED) as archive:
    for i in range(int(start), int(end)):
        name = f"frame-{i:04d}.png"
        frame = Path("/output", name)
        if not 1 <= frame.stat().st_size <= 40960:
            raise ValueError("frame exceeds bound")
        archive.writestr(zipfile.ZipInfo(name), frame.read_bytes())
sys.stdout.buffer.write(Path("/output/frames.zip").read_bytes())
