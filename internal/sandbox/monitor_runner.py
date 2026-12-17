# Shared by fixed isolated runners. Reserve stdout for the existing result
# protocol. Never forward interpreter tracebacks or Docker diagnostics.
import atexit
import base64
import os
import subprocess
import sys
import time

_grid_start = time.monotonic_ns()
_grid_next = 0
_grid_offsets = {"stdout": 0, "stderr": 0}


def grid_usage(force=False):
    global _grid_next
    now = time.monotonic_ns()
    if not force and now < _grid_next:
        return
    _grid_next = now + 2_000_000_000
    try:
        with open("/sys/fs/cgroup/cpu.stat") as f:
            cpu = int(dict(line.split() for line in f)["usage_usec"])
        with open("/sys/fs/cgroup/memory.current") as f:
            memory = int(f.read())
        print("GRID usage", cpu, memory, max(1, (now - _grid_start) // 1000),
              file=sys.stderr, flush=True)
    except (OSError, KeyError, ValueError):
        pass


def grid_follow(stdout, stderr):
    # pread leaves the child's shared file offset and receipt bytes intact.
    for key, file in (("stdout", stdout), ("stderr", stderr)):
        if file is None:
            continue
        offset = _grid_offsets[key]
        while offset < 8193:
            data = os.pread(file.fileno(), min(1536, 8193 - offset), offset)
            if not data:
                break
            print("GRID", key, base64.b64encode(data).decode("ascii"),
                  file=sys.stderr, flush=True)
            offset += len(data)
            _grid_offsets[key] = offset
    grid_usage()


def grid_run(*args, stdout, stderr, private_output=False, **kwargs):
    with subprocess.Popen(*args, stdout=stdout, stderr=stderr, **kwargs) as proc:
        while True:
            try:
                proc.wait(timeout=0.2)
            except subprocess.TimeoutExpired:
                pass
            grid_follow(None if private_output else stdout, stderr)
            if proc.returncode is not None:
                return proc


grid_usage()
atexit.register(grid_usage, True)
