"""Container-side runner for an owner-approved, prevalidated project."""
import base64
import json
import os
from pathlib import Path
import stat
import subprocess
import sys
import zipfile

# The host independently verifies the exact archive digest and its entries
# before mounting it read-only. Use only those entries and ignore permissions.
with zipfile.ZipFile("/input/project.zip") as archive:
    for item in archive.infolist():
        destination = Path("/project", item.filename)
        if item.is_dir():
            destination.mkdir(parents=True, exist_ok=True)
            continue
        destination.parent.mkdir(parents=True, exist_ok=True)
        with archive.open(item) as src, destination.open("xb") as dst:
            while chunk := src.read(65536):
                dst.write(chunk)

bootstrap = """
import resource
import runpy
import sys
import sysconfig
resource.setrlimit(resource.RLIMIT_FSIZE, (131072, 131072))
entry = sys.argv[1]
sys.argv = sys.argv[1:]
sys.path += [sysconfig.get_path("purelib"), sysconfig.get_path("platlib")]
sys.path.insert(0, "/project")
runpy.run_path(entry, run_name="__main__")
"""

def encoded(data):
    return base64.b64encode(data).decode("ascii")

with open("/tmp/grid-stdout", "w+b") as stdout, open("/tmp/grid-stderr", "w+b") as stderr:
    proc = grid_run(
        [sys.executable, "-I", "-S", "-B", "-u", "-c", bootstrap,
         str(Path("/project", sys.argv[1])), *sys.argv[2:]],
        stdin=subprocess.DEVNULL, stdout=stdout, stderr=stderr,
        env={"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": "/tmp",
             "TMPDIR": "/tmp", "GRID_INPUT": "/input/dataset",
             "GRID_OUTPUT": "/output", "OPENBLAS_NUM_THREADS": "1",
             "OMP_NUM_THREADS": "1", **{name: os.environ[name] for name in
                 ("GRID_TASK_ID", "GRID_TASK_PARAMETER", "GRID_TASK_PARENTS") if name in os.environ}},
        )
    stdout.seek(0)
    stderr.seek(0)
    logs = {"stdout": encoded(stdout.read(8192)), "stderr": encoded(stderr.read(8192))}

artifacts = []
remaining = 131072
with os.scandir("/output") as entries:
    names = sorted(entry.name for entry in entries)
if len(names) > 8:
    raise ValueError("too many output files")
for name in names:
    fd = os.open("/output/" + name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as file:
        if not stat.S_ISREG(os.fstat(file.fileno()).st_mode):
            raise ValueError("output is not a regular file")
        data = file.read(remaining + 1)
    if len(data) > remaining:
        raise ValueError("output exceeds artifact limit")
    remaining -= len(data)
    artifacts.append({"name": name, "data": encoded(data)})
code = proc.returncode if proc.returncode >= 0 else 128 - proc.returncode
print(json.dumps({"adapter": "grid.python.v1", "exit_status": code,
                  **logs, "artifacts": artifacts}, ensure_ascii=True))
