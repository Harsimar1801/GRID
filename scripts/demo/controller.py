"""Start a dedicated test controller and its loopback-only Compose dependencies."""
import argparse
import hashlib
import os
from pathlib import Path
import secrets
import sys

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from grid_lan import ROOT, WORKER_ID, address, foreground, main, private_dir, run, tool


def initialize(profile, rpc):
    host, _ = address(rpc)
    local = host.startswith("127.")
    env_file = profile / ".env"
    if env_file.exists():
        settings = dict(line.split("=", 1) for line in env_file.read_text().splitlines() if line)
        if settings.get("GRID_RPC_ADDR") != rpc or settings.get("GRID_LAN_WORKERS") != str(not local).lower():
            raise ValueError("profile already uses a different endpoint. Use its original address or a fresh profile")
        return
    pg, access, storage = (secrets.token_hex(24) for _ in range(3))
    settings = {
        "POSTGRES_PASSWORD": pg,
        "GRID_DATABASE_URL": f"postgres://grid:{pg}@127.0.0.1:55432/grid?sslmode=disable",
        "GRID_REDIS_ADDR": "127.0.0.1:56379",
        "GRID_OBJECT_ADDR": "127.0.0.1:59000",
        "GRID_OBJECT_ACCESS": access,
        "GRID_OBJECT_SECRET": storage,
        "GRID_OBJECT_BUCKET": "grid",
        "GRID_OBJECT_TLS": "false",
        "GRID_RPC_ADDR": rpc,
        "GRID_HTTP_ADDR": "127.0.0.1:55052",
        "GRID_LAN_WORKERS": str(not local).lower(),
        "GRID_TLS_DIR": "certs",
        "GRID_LEASE_SECONDS": "60",
        "GRID_HEARTBEAT_INTERVAL": "2s",
        "GRID_HEARTBEAT_SUSPECT_AFTER": "3",
        "GRID_HEARTBEAT_OFFLINE_AFTER": "6",
        "GRID_CHECKPOINT_RETENTION": "24h",
        "GRID_ELASTIC_ENABLED": "true",
    }
    cert = profile / executable("grid-cert")
    run(str(cert), "init" if local else "init-lan", *(() if local else (host,)),
        cwd=profile, env={**clean_env(), "GRID_TLS_DIR": "certs"})
    fd = os.open(env_file, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    with os.fdopen(fd, "w") as stream:
        stream.writelines(f"{key}={value}\n" for key, value in settings.items())


def executable(name):
    return name + (".exe" if os.name == "nt" else "")


def clean_env():
    # Keep local executable discovery and OS settings. Ignore inherited GRID
    # and Compose overrides, including the repository's development credentials.
    return {k: v for k, v in os.environ.items()
            if not k.upper().startswith(("GRID_", "POSTGRES_", "COMPOSE_", "DOCKER_"))}


def compose(profile, *args):
    suffix = hashlib.sha256(os.path.normcase(str(profile)).encode()).hexdigest()[:16]
    run(tool("docker"), "compose", "--project-name", "grid-lan-" + suffix,
        "--env-file", str(profile / ".env"),
        "-f", str(ROOT / "compose.yaml"), *args, cwd=profile, env=clean_env())


def cli():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--profile", required=True, type=Path)
    sub = parser.add_subparsers(dest="command", required=True)
    start = sub.add_parser("start")
    start.add_argument("--rpc", default="127.0.0.1:55051")
    start.add_argument("--build", action="store_true", help="rebuild controller and issuer")
    issue = sub.add_parser("issue")
    issue.add_argument("worker_id")
    issue.add_argument("destination", type=Path)
    sub.add_parser("invite").add_argument("worker_id")
    revoke = sub.add_parser("revoke")
    revoke.add_argument("worker_id")
    sub.add_parser("down")
    args = parser.parse_args()
    profile = private_dir(args.profile)
    if args.command == "start":
        address(args.rpc)
        for name in ("controller", "grid-cert"):
            binary = profile / executable(name)
            if args.build or not binary.is_file():
                run(tool("go"), "build", "-trimpath", "-o", str(binary), "./cmd/" + name,
                    cwd=ROOT, env=clean_env())
        initialize(profile, args.rpc)
        compose(profile, "config", "-q")
        compose(profile, "up", "-d", "--wait", "--wait-timeout", "310")
        foreground(str(profile / executable("controller")), cwd=profile, env=clean_env())
    elif args.command == "down":
        compose(profile, "down", "--timeout", "60")
    else:
        if not WORKER_ID.fullmatch(args.worker_id):
            raise ValueError("invalid worker ID")
        env = {**clean_env(), "GRID_WORKER_ID": args.worker_id}
        value = args.worker_id
        if args.command == "issue":
            value = str(private_dir(args.destination.parent) / args.destination.name)
        run(str(profile / executable("grid-cert")), args.command, value, cwd=profile, env=env)


if __name__ == "__main__":
    main(cli)
