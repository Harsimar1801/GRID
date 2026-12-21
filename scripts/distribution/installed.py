"""Run real installers on an idle test account and exercise installed sidecars."""
import argparse
import base64
import hashlib
import http.client
import io
import json
import os
from pathlib import Path
import secrets
import shutil
import subprocess
import tempfile
import threading
import time
import winreg
import zipfile
from contextlib import contextmanager

from smoke import child, command, request as check_page
from windows import ROOT, sha


UNINSTALL = r"Software\Microsoft\Windows\CurrentVersion\Uninstall"
RUN = r"Software\Microsoft\Windows\CurrentVersion\Run"
WORKER_LOCATION = r"Software\grid\GRID Worker"


def values(path):
    try:
        with winreg.OpenKey(winreg.HKEY_CURRENT_USER, path) as key:
            return {name: (value, kind) for name, value, kind in
                    (winreg.EnumValue(key, n) for n in range(winreg.QueryInfoKey(key)[1]))}
    except FileNotFoundError:
        return None


def profile_hashes(paths):
    return {file: sha(file) for folder in paths for file in folder.rglob("*")
            if file.is_file() and (file.suffix in {".key", ".pem", ".json", ".token"} or file.name == ".env")}


def invoke(exe, *flags, cwd=None, env=None):
    subprocess.run([exe, *flags], cwd=cwd, env=env, timeout=180,
                   check=True, creationflags=subprocess.CREATE_NO_WINDOW)


def api(token, path, *, method="GET", payload=None, content=None, status=200):
    conn = http.client.HTTPConnection("127.0.0.1", 55052, timeout=12)
    try:
        headers = {"Authorization": "Bearer " + token}
        if content:
            headers["Content-Type"] = content
        elif payload is not None:
            headers["Content-Type"] = "application/json"
            payload = json.dumps(payload).encode()
        conn.request(method, path, payload, headers)
        response = conn.getresponse()
        body = response.read()
        if response.status != status:
            # Error envelopes use public, stable error codes. Only print status.
            raise RuntimeError(f"{method} {path} expected {status}, received {response.status}")
        if response.getheader("Content-Type", "").startswith("application/json"):
            return json.loads(body)
        return body, response.getheader("X-Checksum-SHA256")
    finally:
        conn.close()


def agent_request(exe, cwd, env, request, message, *, wait=True):
    @contextmanager
    def framed():
        with child(exe, cwd, env, timeout=130, stderr=subprocess.DEVNULL) as proc:
            encoded = json.dumps(request).encode() + b"\n"
            proc.stdin.write(encoded)
            proc.stdin.flush()
            for line in proc.stdout:
                frame = json.loads(line)
                if frame.get("msg") == message or frame.get("state") == message:
                    def drain():
                        for entry in proc.stdout:
                            event = json.loads(entry)
                            name = event.get("msg")
                            if name in ("worker lifecycle", "execution reported", "review download"):
                                print(f"Worker {name}: {event.get('state', event.get('success', 'received'))}", flush=True)
                    threading.Thread(target=drain, daemon=True).start()
                    yield frame
                    return
                if frame.get("msg") == "desktop error":
                    raise RuntimeError(frame.get("reason", "Worker rejected request"))
            raise RuntimeError(f"Worker did not report {message}")
    if not wait:
        return framed()
    with framed() as frame:
        return frame


def wait_job(token, job):
    stop = time.monotonic() + 95
    while time.monotonic() < stop:
        result = api(token, f"/v1/jobs/{job}")
        if result["state"] == "succeeded":
            return
        if result["state"] in ("failed", "cancelled"):
            raise RuntimeError("Workload failed")
        time.sleep(0.5)
    tasks = api(token, f"/v1/jobs/{job}/tasks")
    states = [task.get("state") for task in tasks]
    raise RuntimeError(f"Workload did not finish. Task states: {states}")


def java(token, exe, scratch, env, request, image):
    api(token, "/v1/runtime-profiles/approve", method="POST",
        payload={"kind": "java", "image_id": image}, status=201)
    inventory = agent_request(exe, scratch, env,
                              dict(request, action="runtime-admit", kind="java", imageID=image),
                              "review inbox")
    profile = next(p for p in inventory["inventory"]["profiles"] if p["kind"] == "java")
    stream = io.BytesIO()
    sample = ROOT / "examples/java/matrix"
    with zipfile.ZipFile(stream, "w", zipfile.ZIP_DEFLATED) as archive:
        for file in sorted(sample.rglob("*")):
            if file.is_file():
                archive.write(file, file.relative_to(sample).as_posix())
    package = stream.getvalue()
    digest = hashlib.sha256(package).hexdigest()
    api(token, "/v1/project-packages", method="POST", payload=package,
        content="application/zip", status=201)
    approval = api(token, "/v1/approval-requests", method="POST", status=201, payload={
        "category": "java", "config": {
            "worker": "install-smoke", "package_sha256": digest, "image_id": image, "jdk_version": profile["version"],
            "main_class": "demo.Main", "cpu_percent": 50, "ram_mib": 256, "heap_mib": 64,
            "compile_timeout_seconds": 25, "run_timeout_seconds": 15,
        },
    })
    invocation = dict(request, kind=approval["id"], imageID=approval["digest"], category="java")
    agent_request(exe, scratch, env, dict(invocation, action="runtime-approve"), "review inbox")
    with agent_request(exe, scratch, env, dict(invocation, action="start"), "registered", wait=False):
        job = api(token, "/v1/workloads/specifications", method="POST", status=201, payload={
            "version": 1, "category": "java",
            "runtime": {"adapter": {"name": "grid.java", "version": 1},
                        "project_sha256": approval["digest"]},
            "inputs": [{"kind": "project-package", "ref": digest}],
        })["job_id"]
        wait_job(token, job)
    tasks = api(token, f"/v1/jobs/{job}/tasks")
    task = (tasks if isinstance(tasks, list) else tasks["tasks"])[0]["id"]
    result = api(token, f"/v1/tasks/{task}/result")
    assert result["compile"]["exit_status"] == 0 and result["run"]["exit_status"] == 0
    assert base64.b64decode(result["run"]["stdout"]) == b"32\n"
    jar, jar_hash = api(token, f"/v1/tasks/{task}/artifacts/program.jar")
    assert hashlib.sha256(jar).hexdigest() == jar_hash
    assert "demo/Main.class" in zipfile.ZipFile(io.BytesIO(jar)).namelist()
    manifest_url = f"/v1/jobs/{job}/tasks/{task}/artifacts"
    entry = next(a for a in api(token, manifest_url)["artifacts"] if a["name"] == "program.jar")
    assert api(token, manifest_url + "/" + entry["id"]) == (jar, jar_hash)
    print("PASS installed Java approval, compile, run and artifact", flush=True)


def exercise(controller, worker, scratch, image, upgrade=None, browser=None, legacy_redis_autobind=False):
    profile = scratch / "private"
    profile.mkdir()
    work = scratch / "agent"
    work.mkdir()
    env = {k: v for k, v in os.environ.items() if not k.upper().startswith(
        ("GRID_", "PG", "POSTGRES_", "COMPOSE_", "DOCKER_"))}
    env = {k: v for k, v in env.items() if k.upper() != "PATH"}
    env["Path"] = os.pathsep.join([str(Path(os.environ["SystemRoot"]) / "System32"),
                                 str(Path(shutil.which("docker")).parent)])
    exe = worker / "grid-worker.exe"
    settings = {"address": "127.0.0.1:55051", "cpu": 1, "ram": 512, "tasks": 1, "runtime_cache_mib": 2048}
    request = {"consent": True, "settings": settings}
    without_docker = dict(env, Path=str(Path(os.environ["SystemRoot"]) / "System32"))
    assert agent_request(exe, work, without_docker, dict(request, action="setup-check"),
                         "setup checks")["docker"] == "missing"
    status = agent_request(exe, work, env, dict(request, action="setup-check"), "setup checks")["docker"]
    if status != "ready":
        raise RuntimeError(f"Worker Docker diagnostic reported {status}")
    print("PASS installed worker dependency diagnostics with and without Docker on PATH", flush=True)

    invoke(controller / "grid-cert.exe", "init", cwd=profile, env=env)
    token = (profile / ".grid/operator.token").read_text().strip()
    pg, access, secret = [secrets.token_hex(24) for _ in range(3)]
    env.update(POSTGRES_PASSWORD=pg, GRID_OBJECT_ACCESS=access, GRID_OBJECT_SECRET=secret,
               GRID_OBJECT_ADDR="127.0.0.1:59000", GRID_OBJECT_BUCKET="grid", GRID_OBJECT_TLS="false",
               GRID_RPC_ADDR=settings["address"], GRID_HTTP_ADDR="127.0.0.1:55052",
               GRID_LEASE_SECONDS="60", GRID_ELASTIC_ENABLED="true",
               GRID_DATABASE_URL=f"postgres://grid:{pg}@127.0.0.1:55432/grid?sslmode=disable")
    project = "grid-install-smoke-" + secrets.token_hex(8)
    docker = shutil.which("docker", path=env["Path"])
    compose_file = controller / "compose.yaml"
    if legacy_redis_autobind:
        fixed = '"127.0.0.1:56379:6379"'
        old = compose_file.read_text(encoding="utf8")
        if old.count(fixed) != 1:
            raise RuntimeError("Expected fixed Redis port in the legacy fixture")
        compose_file = scratch / "legacy-compose.yaml"
        compose_file.write_text(old.replace(fixed, '"127.0.0.1::6379"'), encoding="utf8")
        print("Using an alternate loopback Redis binding for the legacy test fixture", flush=True)
    def command_for(file):
        return ("--host", "npipe:////./pipe/dockerDesktopLinuxEngine",
                "compose", "-p", project, "-f", file)

    def start_services(compose):
        invoke(docker, *compose, "up", "-d", "--wait", "--pull", "never", cwd=profile, env=env)
        binding = subprocess.check_output([docker, *compose, "port", "redis", "6379"],
                                          cwd=profile, env=env, timeout=15, text=True).strip()
        host, sep, port = binding.partition(":")
        if host != "127.0.0.1" or not sep or not port.isascii() or not port.isdecimal() or not 0 < int(port) <= 65535:
            raise RuntimeError("Invalid Redis loopback binding in smoke test")
        env["GRID_REDIS_ADDR"] = binding

    compose = command_for(compose_file)
    controller_exe = controller / "controller.exe"
    try:
        start_services(compose)
        with child(controller_exe, profile, env, timeout=180, stderr=subprocess.DEVNULL) as engine:
            assert engine.stdout.readline().strip() == b"ready"
            assert check_page(3000, "/") == (controller / "dashboard/index.html").read_bytes()
            assert check_page(55052, "/readyz")
            print("PASS installed dashboard HTTP entry and API readiness", flush=True)
            if browser:
                rendered = subprocess.check_output([
                    browser, "--headless", "--disable-gpu", "--no-first-run", "--no-default-browser-check",
                    "--user-data-dir=" + str(scratch / "browser"), "--dump-dom", "--virtual-time-budget=4500",
                    "http://127.0.0.1:3000/",
                ], timeout=25, env=env, stderr=subprocess.DEVNULL)
                search = b"aria-label=\"Settings\""
                if search not in rendered:
                    raise RuntimeError("Packaged dashboard did not render navigation")
                print("PASS installed dashboard rendered in a temporary Chromium profile", flush=True)
            assert command(engine, "check") == b"storage-ok"
            response = command(engine, "invite install-smoke")
            assert response.startswith(b"invite ")
            worker_env = {k: v for k, v in env.items() if not k.startswith(("GRID_", "POSTGRES_"))}
            frame = agent_request(exe, work, worker_env, dict(request, action="setup-pair",
                                  code=response[7:].decode()), "enrolled")
            assert engine.stdout.readline().strip() == b"paired"
            request["pin"] = frame["fingerprint"]
            settings["image"] = agent_request(exe, work, worker_env,
                dict(request, action="setup-prepare"), "setup prepared")["image"]
            assert "install-smoke" in json.dumps(api(token, "/v1/workers"))
        print("PASS installed controller, PostgreSQL/Redis/SeaweedFS, storage, TLS pairing and runtime preparation", flush=True)
        with child(controller_exe, profile, env, timeout=180, stderr=subprocess.DEVNULL) as engine:
            assert engine.stdout.readline().strip() == b"ready"
            assert "install-smoke" in json.dumps(api(token, "/v1/workers"))
            with agent_request(exe, work, worker_env, dict(request, action="start"), "registered", wait=False):
                boundary = "grid-smoke"
                csv = b"name,region\nAda,west\nAlan,east\nBob,west\n"
                multipart = (f'--{boundary}\r\nContent-Disposition: form-data; name="file"; filename="sample.csv"\r\n'
                             f'Content-Type: text/csv\r\n\r\n').encode() + csv + f"\r\n--{boundary}--\r\n".encode()
                dataset = api(token, "/v1/datasets?name=sample&format=csv", method="POST", payload=multipart,
                              content=f"multipart/form-data; boundary={boundary}", status=201)["id"]
                job = api(token, f"/v1/datasets/{dataset}/jobs", method="POST", status=201, payload={
                    "operation": {"kind": "csv.filter", "filter": {"field": "region", "compare": "eq", "value": "west"}},
                    "max_records": 1, "checkpoint_records": 0,
                })["job_id"]
                wait_job(token, job)
            data, checksum = api(token, f"/v1/jobs/{job}/artifact")
            assert data == b"name,region\nAda,west\nBob,west\n" and hashlib.sha256(data).hexdigest() == checksum
            print("PASS dataset execution with installed worker and verified CSV artifact", flush=True)
            if image and not upgrade:
                java(token, exe, work, worker_env, request, image)
        if upgrade:
            upgrade()
            compose = command_for(controller / "compose.yaml")
            start_services(compose)
        with child(controller_exe, profile, env, stderr=subprocess.DEVNULL) as engine:
            assert engine.stdout.readline().strip() == b"ready"
            assert api(token, f"/v1/jobs/{job}/artifact") == (data, checksum)
            assert agent_request(exe, work, worker_env, dict(request, action="setup-test"),
                                 "setup verified")
        print("PASS dataset artifact and worker identity after restart"
              + (" across the installer upgrade" if upgrade else ""), flush=True)
        if image and upgrade:
            with child(controller_exe, profile, env, timeout=180, stderr=subprocess.DEVNULL) as engine:
                assert engine.stdout.readline().strip() == b"ready"
                java(token, exe, work, worker_env, request, image)
    finally:
        invoke(docker, *compose, "down", "--volumes", cwd=profile, env=env)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("release", type=Path)
    parser.add_argument("--upgrade-from", type=Path)
    parser.add_argument("--workloads", action="store_true")
    parser.add_argument("--legacy-redis-autobind", action="store_true",
                        help="Use a Docker-assigned Redis port in the disposable upgrade fixture")
    parser.add_argument("--java-image")
    parser.add_argument("--browser", type=Path)
    parser.add_argument("--native-worker", action="store_true", help="Also exercise the installed Tauri window on an interactive desktop")
    args = parser.parse_args()
    if args.legacy_redis_autobind and not (args.workloads and args.upgrade_from):
        parser.error("--legacy-redis-autobind requires --upgrade-from and --workloads")
    release = args.release.resolve()
    roles = ("Controller", "Worker")
    appdata = Path(os.environ["LOCALAPPDATA"])
    default_controller = appdata / "Programs/GRID Controller"
    default_worker = appdata / "GRID Worker"
    before = values(WORKER_LOCATION)
    entries = [UNINSTALL + r"\GRIDController", UNINSTALL + r"\GRID Worker"]
    if any(values(key) is not None for key in entries) or default_controller.exists() or default_worker.exists():
        raise RuntimeError("Use an account without an installed GRID release")
    if (values(RUN) or {}).get("GRID Worker") is not None:
        raise RuntimeError("Use a test account without existing GRID startup registration")
    if before and (before.get("", (None,))[0] != str(default_worker) or set(before) - {"", "Installer Language"}):
        raise RuntimeError("Unexpected prior worker location")
    profiles = [appdata / "GRID-LAN/controller", appdata / "local.grid.worker"]
    original = profile_hashes(profiles)
    with tempfile.TemporaryDirectory(prefix="grid-install-smoke-") as tmp:
        tmp = Path(tmp)
        paths = {role: tmp / role for role in roles}

        def install(source):
            for index, role in enumerate(roles):
                directory = paths[role]
                setup = next(source.glob(f"GRID {role}_*_x64-setup.exe"))
                sums = (source / "SHA256SUMS.txt").read_text().splitlines()
                if sha(setup) + "  " + setup.name not in sums:
                    raise RuntimeError("Unexpected installer checksum")
                invoke(setup, "/S", "/NS", f"/D={directory}")
                entry = values(entries[index]) or {}
                expected = setup.name.split("_")[1]
                assert entry.get("DisplayVersion", (None,))[0] == expected
                assert (directory / "Uninstall.exe").exists()
                assert profile_hashes(profiles) == original
                assert (values(RUN) or {}).get("GRID Worker") is None
                print(f"PASS {role} {expected} install and profile retention", flush=True)

        try:
            install(args.upgrade_from.resolve() if args.upgrade_from else release)
            if args.workloads:
                upgrade = (lambda: install(release)) if args.upgrade_from else None
                exercise(paths["Controller"], paths["Worker"], tmp, args.java_image, upgrade, args.browser,
                         args.legacy_redis_autobind)
            elif args.upgrade_from:
                install(release)
            if args.native_worker:
                powershell = Path(os.environ["SystemRoot"]) / "System32/WindowsPowerShell/v1.0/powershell.exe"
                result = subprocess.run([
                    powershell, "-NoProfile", "-File", ROOT / "apps/desktop/tests/windows-smoke.ps1",
                    "-Binary", paths["Worker"] / "grid-desktop.exe",
                ], env=dict(os.environ, WEBVIEW2_USER_DATA_FOLDER=str(tmp / "worker-webview")),
                    timeout=100, check=True, capture_output=True, text=True,
                    creationflags=subprocess.CREATE_NO_WINDOW)
                if "All native views loaded without starting the worker." not in result.stdout:
                    raise RuntimeError("Native worker smoke did not confirm rendering and stopped state")
                print(result.stdout.strip(), flush=True)
        finally:
            for index, role in enumerate(roles):
                directory = paths.get(role)
                if directory and (directory / "Uninstall.exe").exists():
                    invoke(directory / "Uninstall.exe", "/S")
                    deadline = time.monotonic() + 15
                    while values(entries[index]) is not None or directory.exists():
                        if time.monotonic() > deadline:
                            raise RuntimeError(f"{role} left install files or registration")
                        time.sleep(0.25)
                    assert profile_hashes(profiles) == original
                    print(f"PASS {role} uninstall and profile retention", flush=True)
            if values(WORKER_LOCATION) is not None:
                winreg.DeleteKey(winreg.HKEY_CURRENT_USER, WORKER_LOCATION)
            if before is not None:
                with winreg.CreateKey(winreg.HKEY_CURRENT_USER, WORKER_LOCATION) as key:
                    for name, (value, kind) in before.items():
                        winreg.SetValueEx(key, name, 0, kind, value)


if __name__ == "__main__":
    main()
