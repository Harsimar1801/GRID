"""Shared helpers for the private GRID trial scripts."""
import hashlib
import http.client
import ipaddress
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
from datetime import datetime, timezone

WORKER_ID = re.compile(r"[A-Za-z0-9][A-Za-z0-9_.-]{0,63}")
SHA256 = re.compile(r"[0-9a-f]{64}")
IMAGE = "grid-lines:v1"
KIT_IMAGE = "grid-lines:lan-kit"
PRIVATE = [ipaddress.ip_network(n) for n in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16")]
ROOT = Path(__file__).resolve().parents[1]


def address(value, loopback=False):
    host, separator, port = value.rpartition(":")
    if not separator or not port.isascii() or not port.isdecimal() or not 1 <= int(port) <= 65535:
        raise ValueError("expected IPv4:port")
    ip = ipaddress.IPv4Address(host)
    if ip not in ipaddress.ip_network("127.0.0.0/8") and (
        loopback or not any(ip in network for network in PRIVATE)
    ):
        raise ValueError("address outside the permitted scope")
    return host, int(port)


def now():
    return datetime.now(timezone.utc).isoformat()


def digest(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def write_json(path, value):
    temp = path.with_name(path.name + ".tmp")
    with temp.open("w", encoding="utf-8") as stream:
        json.dump(value, stream, indent=2)
        stream.write("\n")
    temp.replace(path)


def read_json(path):
    return json.loads(path.read_text(encoding="utf-8"))


def private_dir(path):
    """Use an owner-only parent on Windows. New Linux paths are mode 0700."""
    path = path.absolute()
    if path.resolve() != path:
        raise ValueError("expected a private directory without symlinks or junctions")
    path.mkdir(mode=0o700, parents=True, exist_ok=True)
    if os.name != "nt" and path.stat().st_mode & 0o077:
        raise ValueError("expected a private directory without symlinks or junctions")
    return path


def tool(name):
    resolved = shutil.which(name)
    if not resolved:
        raise ValueError(f"{name} is required on PATH")
    return resolved


def run(*args, cwd=None, env=None, capture=False):
    return subprocess.run(args, cwd=cwd, env=env, check=True, text=True,
                          stdout=subprocess.PIPE if capture else None).stdout


def foreground(binary, cwd, env):
    # Terminal Ctrl+C reaches the child too. Give its graceful shutdown
    # time to finish before this launcher returns.
    with subprocess.Popen([binary], cwd=cwd, env=env) as child:
        try:
            code = child.wait()
        except KeyboardInterrupt:
            code = child.wait(timeout=65)
        if code:
            raise subprocess.CalledProcessError(code, [binary])


def local_docker(*args, capture=False):
    host = "npipe:////./pipe/docker_engine" if os.name == "nt" else "unix:///var/run/docker.sock"
    return run(tool("docker"), "--host", host, *args, capture=capture)


def docker_check():
    settings = local_docker("info", "--format", "{{.OSType}} {{.CgroupVersion}} "
                            "{{.CPUCfsQuota}} {{.MemoryLimit}} {{.SwapLimit}} {{.PidsLimit}}", capture=True)
    if settings.strip() != "linux 2 true true true true":
        raise ValueError("local Docker needs Linux containers and cgroup v2 CPU, memory, swap and PID limits")


def image_pin(tag=IMAGE):
    value = local_docker("image", "inspect", tag, "--format", "{{.Id}}", capture=True).strip()
    if not value.startswith("sha256:") or not SHA256.fullmatch(value[7:]):
        raise ValueError("invalid image ID")
    return value


class API:
    """Direct loopback HTTP only. No proxy, redirect, URL input or token arguments."""
    def __init__(self, endpoint, token_path):
        self.host, self.port = address(endpoint, loopback=True)
        self.token = token_path.read_text(encoding="ascii").strip()
        if len(self.token) < 16 or any(ord(c) < 33 or ord(c) > 126 for c in self.token):
            raise ValueError("invalid local operator token file")

    def request(self, method, path, data=None, headers=None, handler=None, expected=(200,)):
        conn = http.client.HTTPConnection(self.host, self.port, timeout=60)
        try:
            conn.request(method, path, data, {"Authorization": "Bearer " + self.token, **(headers or {})})
            response = conn.getresponse()
            if response.status not in expected:
                raise APIError(method, path.split("?")[0], response.status)
            if handler:
                return handler(response)
            return None if response.status == 204 else json.load(response)
        finally:
            conn.close()


class APIError(ValueError):
    def __init__(self, method, path, status):
        super().__init__(f"{method} {path} returned HTTP {status}")
        self.status = status


def api_options(parser):
    parser.add_argument("--http", default="127.0.0.1:55052")
    parser.add_argument("--token-file", required=True, type=Path)


def main(entry):
    try:
        entry()
    except KeyboardInterrupt:
        raise SystemExit(130) from None
    except (OSError, ValueError, KeyError, subprocess.CalledProcessError) as exc:
        # CalledProcessError embeds command arguments. Keep those out of logs.
        message = f"dependency command failed with exit {exc.returncode}" if isinstance(
            exc, subprocess.CalledProcessError) else str(exc)
        print(f"GRID: {message}", file=sys.stderr)
        raise SystemExit(1) from None
