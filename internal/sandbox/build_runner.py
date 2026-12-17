"""GRID build v1. Only runs in a prepared, network-isolated Linux container."""
import base64
import hashlib
import json
import os
from pathlib import Path
import resource
import shutil
import stat
import subprocess
import sys
import tempfile
import zipfile

adapter, request = sys.argv[1], json.loads(sys.argv[2])
profile = request["profile"]
root = Path("/project")
with zipfile.ZipFile("/input/project.zip") as archive:
    for item in archive.infolist():
        if item.is_dir() or item.filename == "grid.json":
            continue
        target = root / item.filename
        target.parent.mkdir(parents=True, exist_ok=True)
        with archive.open(item) as source, target.open("xb") as out:
            shutil.copyfileobj(source, out, 65536)

env = {"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": "/tmp", "TMPDIR": "/tmp",
       "LC_ALL": "C.UTF-8", "SOURCE_DATE_EPOCH": "1577836800"}
jvm = ("-Xmx192m -XX:ActiveProcessorCount=1 -XX:+UseSerialGC -XX:-UsePerfData "
       "-Duser.home=/tmp -XX:+DisableAttachMechanism -Dfile.encoding=UTF-8")
if profile == "cmake":
    commands = [["cmake", "-S", ".", "-B", "out", "-DCMAKE_BUILD_TYPE=Release"],
                ["cmake", "--build", "out", "--parallel", "1", "--target", "grid"]]
    output = root / "out/libgrid.a"
elif profile == "maven":
    env["MAVEN_OPTS"] = jvm
    commands = [["mvn", "-B", "-o", "-ntp", "-Dmaven.repo.local=/usr/share/maven-repo",
                 "org.apache.maven.plugins:maven-compiler-plugin:3.10.1:compile",
                 "org.apache.maven.plugins:maven-jar-plugin:3.3.0:jar"]]
    output = root / "target/grid-1.jar"
elif profile == "gradle":
    env.update(GRADLE_USER_HOME="/project/cache", GRADLE_OPTS=jvm)
    commands = [["gradle", "--offline", "--no-daemon", "--max-workers=1", "jar"]]
    output = root / "build/libs/grid.jar"
elif profile == "go":
    env.update(GOPROXY="off", GOSUMDB="off", GOTOOLCHAIN="local", CGO_ENABLED="0",
               GOWORK="off", GOENV="off", GOMAXPROCS="1", GOCACHE="/project/cache",
               GOTMPDIR="/project", GOPATH="/project/gopath")
    commands = [["go", "build", "-buildmode=archive", "-mod=readonly", "-p=1",
                 "-trimpath", "-buildvcs=false", "-o", "/output/grid.a", "."]]
    output = Path("/output/grid.a")
elif profile == "node":
    commands = [["node", "--max-old-space-size=192", "build.js"]]
    output = Path("/output/grid.js")
else:
    raise ValueError("invalid profile")

def encode(data):
    return base64.b64encode(data).decode("ascii")

def limits():
    resource.setrlimit(resource.RLIMIT_FSIZE, (4194304, 4194304))

report = {"adapter": adapter, "profile": profile, "approval_sha256": request["approval"]}
with tempfile.TemporaryFile() as stdout, tempfile.TemporaryFile() as stderr:
    for command in commands:
        code = grid_run(command, stdin=subprocess.DEVNULL, stdout=stdout, stderr=stderr,
                        env=env, cwd=root, preexec_fn=limits).returncode
        if code != 0:
            break
    if code == 0:
        try:
            fd = os.open(output, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
            with os.fdopen(fd, "rb") as artifact:
                if not stat.S_ISREG(os.fstat(fd).st_mode):
                    raise ValueError()
                data = artifact.read(245761)
            if not 0 < len(data) <= 245760:
                raise ValueError()
            name = "grid.jar" if profile == "maven" else output.name
            report["artifact"] = {"name": name, "sha256": hashlib.sha256(data).hexdigest(),
                                  "data": encode(data)}
        except (OSError, ValueError):
            code = 1
            stderr.write(b"GRID: missing, unsafe, empty or oversized build artifact\n")
            stderr.flush()
    grid_follow(stdout, stderr)
    stdout.seek(0)
    stderr.seek(0)
    report["build"] = {"exit_status": code if code >= 0 else 128 - code,
                       "stdout": encode(stdout.read(8192)), "stderr": encode(stderr.read(8192))}
print(json.dumps(report))
