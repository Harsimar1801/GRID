"""Offline release check. No installation, active profile or database required."""
from pathlib import Path
import json
import os
import socket
import subprocess
import tempfile
import argparse
import secrets
import http.client
import threading
from contextlib import contextmanager

from windows import ROOT, DESKTOP, sha


@contextmanager
def child(exe, cwd, env, timeout=50, stderr=subprocess.PIPE):
    with subprocess.Popen([exe, "--desktop"], cwd=cwd, env=env, stdin=subprocess.PIPE,
                          stdout=subprocess.PIPE, stderr=stderr) as proc:
        watchdog = threading.Timer(timeout, proc.kill)
        watchdog.start()
        try:
            yield proc
        finally:
            proc.stdin.close()
            try:
                proc.wait(timeout=20)
            except subprocess.TimeoutExpired:
                proc.kill()
                raise
            finally:
                watchdog.cancel()
        if proc.returncode:
            raise RuntimeError("Desktop subprocess exited unsuccessfully")


def request(port, path, token=None):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
    try:
        conn.request("GET", path, headers={"Authorization": "Bearer " + token} if token else {})
        response = conn.getresponse()
        if response.status != 200:
            raise RuntimeError(f"Unexpected {path} status {response.status}")
        return response.read()
    finally:
        conn.close()


def command(proc, action):
    proc.stdin.write(action.encode() + b"\r\n")
    proc.stdin.flush()
    return proc.stdout.readline().strip()


def integration(scratch, folder, version, env, pg):
    subprocess.run([os.getenv("SEVENZIP", "7z"), "e", folder / f"GRID Worker_{version}_x64-setup.exe",
                    "grid-worker.exe", "-o" + str(scratch), "-bso0"], check=True)
    profile = scratch / "private"
    token = (profile / ".grid/operator.token").read_text().strip()
    data = scratch / "database"
    worker = scratch / "agent"
    worker.mkdir()
    password = secrets.token_hex(32)
    pw = scratch / "pg-pass"
    pw.write_text(password + "\n", encoding="ascii")
    subprocess.run([pg / "initdb.exe", "-D", data, "-U", "grid", "-A", "scram-sha-256",
                    "--pwfile", pw, "--locale=C", "-E", "UTF8"], env=env, check=True,
                   stdout=subprocess.DEVNULL)
    pw.unlink()
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    ctl = [pg / "pg_ctl.exe", "-D", data, "-w"]
    subprocess.run(ctl + ["-l", scratch / "db.log", "-o", f"-p {port} -h 127.0.0.1", "start"],
                   env=env, check=True)
    try:
        env = dict(env, GRID_DATABASE_URL=f"postgres://grid:{password}@127.0.0.1:{port}/postgres?sslmode=disable")
        with child(scratch / "controller.exe", profile, env) as controller:
            line = controller.stdout.readline().strip()
            if line != b"ready":
                if not line:
                    errors = controller.stderr.read()
                    for reason in ("connect or migrate PostgreSQL failed", "bind gRPC failed", "bind HTTP failed",
                                   "configuration", "dashboard address busy", "configure worker health or balancing failed",
                                   "cluster registry unavailable", "panic:", "desktop requires private pipes"):
                        if reason.encode() in errors:
                            print(reason)
                    log = (scratch / "db.log").read_text(errors="replace")
                    for symptom in ("authentication failed", "does not exist", "syntax error", "ERROR:", "FATAL:"):
                        if symptom in log:
                            print(symptom)
                else:
                    print("Unexpected private pipe output")
                raise RuntimeError("Controller did not start")
            request(55052, "/readyz")
            if request(3000, "/") != (scratch / "dashboard/index.html").read_bytes():
                raise RuntimeError("Static dashboard mismatch")
            if command(controller, "check") != b"storage-error":
                raise RuntimeError("Expected missing storage diagnostic")
            reply = command(controller, "invite distribution-smoke")
            if not reply.startswith(b"invite ") or len(reply) != 33:
                raise RuntimeError("No private invitation")
            req = {"action": "setup-pair", "consent": True, "code": reply[7:].decode(),
                   "settings": {"address": "127.0.0.1:55051", "cpu": 1, "ram": 512, "tasks": 1}}
            with child(scratch / "grid-worker.exe", worker, {k: v for k, v in env.items() if k != "GRID_DATABASE_URL"}) as agent:
                agent.stdin.write(json.dumps(req).encode() + b"\n")
                agent.stdin.flush()
                messages = [json.loads(line).get("msg") for line in agent.stdout]
                if "enrolled" not in messages or "isolated execution enabled" in messages:
                    raise RuntimeError("Expected enrollment without participation")
            if controller.stdout.readline().strip() != b"paired":
                raise RuntimeError("Pairing event missing")
        with child(scratch / "controller.exe", profile, env) as controller:
            if controller.stdout.readline().strip() != b"ready" or b"distribution-smoke" not in request(55052, "/v1/workers", token):
                raise RuntimeError("Worker missing after restart")
            if command(controller, "revoke distribution-smoke") != b"revoked":
                raise RuntimeError("Revocation failed")
        print("PASS dashboard, readiness, storage-error, pairing, enrollment, shutdown, restart and revocation")
    finally:
        subprocess.run(ctl + ["-m", "fast", "stop"], env=env, check=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--postgres-bin", type=Path, help="Also run loopback enrollment with a new disposable PostgreSQL database")
    args = parser.parse_args()
    version = json.loads((DESKTOP / "tauri.conf.json").read_text(encoding="utf-8-sig"))["version"]
    folder = ROOT / "dist/windows" / version
    sums = (folder / "SHA256SUMS.txt").read_text(encoding="ascii").splitlines()
    for role in ("Controller", "Worker"):
        name = f"GRID {role}_{version}_x64-setup.exe"
        if sha(folder / name) + "  " + name not in sums:
            raise ValueError("Unexpected installer checksum")
    print("PASS distribution hashes")
    env = {k: v for k, v in os.environ.items() if not k.upper().startswith(("GRID_", "PG"))}
    with tempfile.TemporaryDirectory() as scratch, socket.socket() as blocked:
        scratch = Path(scratch)
        bundle = folder / f"GRID Controller_{version}_x64-setup.exe"
        subprocess.run([os.getenv("SEVENZIP", "7z"), "x", bundle, "-o" + str(scratch),
                        "-bso0"], check=True)
        profile = scratch / "private"
        profile.mkdir()
        subprocess.run([scratch / "grid-cert.exe", "init"], cwd=profile, env=env, check=True)
        # Own the port without listening. The controller must fail before ready.
        blocked.bind(("127.0.0.1", 0))
        port = blocked.getsockname()[1]
        (profile / ".env").write_text(
            "GRID_RPC_ADDR=127.0.0.1:55051\nGRID_HTTP_ADDR=127.0.0.1:55052\n"
            "GRID_LEASE_SECONDS=60\nGRID_TLS_DIR=.grid\n"
            f"GRID_DATABASE_URL=postgres://grid@127.0.0.1:{port}/grid?sslmode=disable\n",
            encoding="ascii")
        with subprocess.Popen([scratch / "controller.exe", "--desktop"], cwd=profile,
                              stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                              stderr=subprocess.PIPE, env=env) as proc:
            try:
                proc.wait(timeout=25)
            except subprocess.TimeoutExpired:
                proc.kill()
                raise
            stdout, stderr = proc.communicate()
            if proc.returncode != 1 or stdout or b"connect or migrate PostgreSQL failed" not in stderr:
                raise RuntimeError("Expected database refusal without readiness. Check port 3000 and profile settings.")
        print("PASS extracted certificate issuer, private pipes and unavailable database refusal")
        if args.postgres_bin:
            integration(scratch, folder, version, env, args.postgres_bin)


if __name__ == "__main__":
    main()
