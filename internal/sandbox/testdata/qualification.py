"""Local GRID isolation check. No user input, network requests or host mounts."""
import os
import resource
import signal
from pathlib import Path

signal.alarm(5)
if not __debug__:
    raise RuntimeError("checks disabled")
assert os.getuid() == os.getgid() == 65532
assert set(os.getgroups()) <= {65532}
assert set(os.environ) <= {"HOME", "PATH", "TMPDIR", "OMP_NUM_THREADS",
                          "OPENBLAS_NUM_THREADS", "LC_CTYPE"}
assert os.getcwd() == "/output"
assert not Path("/var/run/docker.sock").exists()
assert set(os.listdir("/sys/class/net")) == {"lo"}
status = dict(line.split(":", 1) for line in Path("/proc/self/status").read_text().splitlines())
for key in ("CapInh", "CapPrm", "CapEff", "CapBnd", "CapAmb"):
    assert int(status[key], 16) == 0
assert int(status["NoNewPrivs"]) == 1 and int(status["Seccomp"]) == 2
assert resource.getrlimit(resource.RLIMIT_CORE) == (0, 0)
assert resource.getrlimit(resource.RLIMIT_NOFILE) == (256, 256)
cg = Path("/sys/fs/cgroup")
quota, period = map(int, (cg / "cpu.max").read_text().split())
assert 0 < quota * 4 <= period
assert int((cg / "memory.max").read_text()) == 192 << 20
assert int((cg / "memory.swap.max").read_text()) == 0
assert int((cg / "pids.max").read_text()) == 64
mounts = {}
for line in Path("/proc/self/mountinfo").read_text().splitlines():
    fields = line.split()
    mounts[fields[4]] = (set(fields[5].split(",")), fields[fields.index("-") + 1])
assert "ro" in mounts["/"][0]
for path, size, access in (("/input", 1, "ro"), ("/tmp", 4, "rw"), ("/output", 1, "rw")):
    flags, fs = mounts[path]
    assert fs == "tmpfs" and {access, "nodev", "nosuid", "noexec"} <= flags
    stat = os.statvfs(path)
    assert stat.f_blocks * stat.f_frsize <= size << 20
assert not os.listdir("/input")
Path("/tmp/sample").write_text("1 2 3 4")
values = map(int, Path("/tmp/sample").read_text().split())
Path("result").write_text(str(sum(x*x for x in values)))
assert Path("result").read_text() == "30"
print("GRID_ISOLATION_OK")
