"""Fixed container entry point. The worker validates the ZIP and stage config."""
import base64
import hashlib
import json
import os
from pathlib import Path
import resource
import re
import shutil
import stat
import subprocess
import sys
import zipfile

adapter, request = sys.argv[1], json.loads(sys.argv[2])
compile_stage = request["stage"] in ("compile", "unit", "link")
unit_stage = request["stage"] == "unit"
java = adapter == "grid.java.v1"
jars = {jar["path"]: jar["sha256"] for jar in request.get("jars", [])}
with zipfile.ZipFile("/input/project.zip") as archive:
    if java:
        files = request["sources"] if compile_stage else request.get("inputs", [])
        members = [archive.getinfo(name) for name in [*files, *jars]]
    elif compile_stage:
        members = [
            item for item in archive.infolist()
            if Path(item.filename).suffix in {".c", ".cc", ".cpp", ".cxx", ".h", ".hpp", ".hh"}
        ]
    else:
        members = [archive.getinfo(name) for name in request.get("inputs", [])]
    for member in members:
        destination = Path("/project", member.filename)
        destination.parent.mkdir(parents=True, exist_ok=True)
        with archive.open(member) as source, destination.open("xb") as output:
            shutil.copyfileobj(source, output, 65536)
        if member.filename in jars and hashlib.sha256(destination.read_bytes()).hexdigest() != jars[member.filename]:
            raise ValueError("dependency integrity")

if java:
    print("GRID dependencies ready", file=sys.stderr, flush=True)
    flags = [f'-Xmx{request["heap"]}m', "-XX:ActiveProcessorCount=1",
             "-XX:+UseSerialGC", "-XX:-UsePerfData", "-XX:+DisableAttachMechanism",
             "-XX:MaxMetaspaceSize=64m", "-XX:ReservedCodeCacheSize=24m",
             "-XX:MaxDirectMemorySize=16m", "-Xss512k"]
    launcher = ["-J" + flag for flag in flags]
    class_path = ":".join(["/classes" if compile_stage else "/input/program",
                           *[str(Path("/project", name)) for name in jars]])
    main_class = request["main_class"]
    if compile_stage:
        command = ["javac", *launcher, "-encoding", "UTF-8", "-proc:none",
                   "-implicit:none", "-sourcepath", "/classes", "-classpath", class_path, "-d", "/classes",
                   *[str(Path("/project", name)) for name in request["sources"]]]
    else:
        if hashlib.sha256(Path("/input/program").read_bytes()).hexdigest() != request["digest"]:
            raise ValueError("JAR integrity")
        command = ["java", *flags, "-cp", class_path, main_class]
elif compile_stage:
    command = request["command"]
    if request["stage"] == "link":
        objects = Path("/tmp/grid-objects")
        objects.mkdir()
        with zipfile.ZipFile("/input/program") as archive:
            for i in range(request["objects"]):
                name = f"{i:02d}.o"
                content = archive.read(name)
                if len(content) > 131072:
                    raise ValueError("object exceeds artifact limit")
                (objects / name).write_bytes(content)
else:
    program = Path("/input/program").read_bytes()
    if hashlib.sha256(program).hexdigest() != request["digest"]:
        raise ValueError("executable integrity")
    local = Path("/program/program")
    local.write_bytes(program)
    local.chmod(0o500)
    command = [str(local)]

def limit_output():
    resource.setrlimit(resource.RLIMIT_FSIZE, (524288, 524288))

def encoded(data):
    return base64.b64encode(data).decode("ascii")

with open("/tmp/grid-stdout", "w+b") as stdout, open("/tmp/grid-stderr", "w+b") as stderr:
    environment = {"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": "/tmp", "TMPDIR": "/tmp",
                   "GRID_INPUT": "/project", "GRID_OUTPUT": "/output", "LC_ALL": "C"}
    if not compile_stage:
        for name in ("GRID_TASK_ID", "GRID_TASK_PARAMETER", "GRID_TASK_PARENTS"):
            if name in request.get("task", {}):
                environment[name] = request["task"][name]
    if java:
        environment["PATH"] += ":/opt/java/openjdk/bin"
    def run(args, output=stdout):
        return grid_run(args, stdin=subprocess.DEVNULL, stdout=output, stderr=stderr,
                        cwd="/project", preexec_fn=limit_output, private_output=output is not stdout,
                        env=environment).returncode

    code = 0
    if java and compile_stage:
        with open("/tmp/grid-javac-version", "w+b") as version:
            code = run(["javac", *launcher, "-version"], version)
            version.seek(0)
            expected = ("javac " + request["version"]).encode("ascii")
            if code == 0 and version.read(4096).strip() != expected:
                stderr.write(b"GRID: javac differs from the approved JDK version\n")
                stderr.flush()
                code = 1
    if code == 0:
        code = run(command)
    if code == 0 and java and compile_stage:
        class_file = Path("/classes", *main_class.split(".")).with_suffix(".class")
        with open("/tmp/grid-main", "w+b") as signatures:
            inspected = class_file.is_file() and run(
                ["javap", *launcher, "-classpath", class_path, "-public", main_class], signatures) == 0
            signatures.seek(0)
            valid_main = re.search(rb"(?m)^\s*public static (?:\w+ )*void main\(java\.lang\.String(?:\[\]|\.\.\.)\)(?: throws [^;\r\n]+)?;",
                                   signatures.read(131072))
        if not inspected or not valid_main:
            stderr.write(b"GRID: configured main class must declare public static void main(String[])\n")
            stderr.flush()
            code = 1
        else:
            code = run(["jar", *launcher, "--create", "--file", "/output/program.jar",
                        "--main-class", main_class, "-C", "/classes", "."])
    grid_follow(stdout, stderr)
    stdout.seek(0)
    stderr.seek(0)
    stage = {"exit_status": code if code >= 0 else 128 - code,
             "stdout": encoded(stdout.read(8192)), "stderr": encoded(stderr.read(8192))}

def artifact(name, data):
    return {"name": name, "data": encoded(data), "sha256": hashlib.sha256(data).hexdigest()}

if compile_stage:
    report = {"adapter": adapter, "compile": stage, "artifacts": []}
    if code == 0:
        name = "program.jar" if java else "unit.o" if unit_stage else "program.elf"
        program = Path("/output/program.jar" if java else "/output/program").read_bytes()
        if len(program) > 131072:
            raise ValueError("build exceeds artifact limit")
        report["executable"] = artifact(name, program)
else:
    outputs = []
    remaining = 98304
    names = sorted(os.listdir("/output"))
    if len(names) > 8:
        raise ValueError("too many output files")
    for name in names:
        fd = os.open("/output/" + name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
        with os.fdopen(fd, "rb") as output:
            if not stat.S_ISREG(os.fstat(output.fileno()).st_mode):
                raise ValueError("output must be a regular file")
            data = output.read(remaining + 1)
        if len(data) > remaining:
            raise ValueError("output exceeds artifact limit")
        remaining -= len(data)
        outputs.append(artifact(name, data))
    report = {"run": stage, "artifacts": outputs}
print(json.dumps(report, ensure_ascii=True))
