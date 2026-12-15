"""Install a verified worker kit in a private profile and start it by consent."""
import argparse
import os
from pathlib import Path
import platform
import shutil
import sys
import tempfile
import zipfile

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from grid_lan import (IMAGE, KIT_IMAGE, SHA256, WORKER_ID, address, digest, docker_check, foreground, image_pin,
                      local_docker, main, private_dir, read_json, run, write_json)

BUNDLE_FILES = {"ca.pem", "worker.pem", "worker.key"}


def activate_image(pin, replace):
    tags = local_docker("image", "ls", "--filter", "reference=" + IMAGE, "--format",
                        "{{.Repository}}:{{.Tag}}", capture=True).splitlines()
    if IMAGE in tags:
        current = image_pin()
        if current == pin:
            return
        if not replace:
            raise ValueError("another runtime image is pinned. Stop the other agents before using --replace-image")
        # Retain an explicit reference so the previous image survives retagging.
        previous = "grid-lines:previous-" + current.removeprefix("sha256:")
        local_docker("image", "tag", current, previous)
    local_docker("image", "tag", pin, IMAGE)
    if image_pin() != pin:
        raise ValueError("could not set the worker runtime image pin")


def install(args):
    address(args.rpc)
    if not WORKER_ID.fullmatch(args.worker_id) or not 64 <= args.memory <= 4096:
        raise ValueError("invalid worker ID or memory cap (64–4096 MiB)")
    if not SHA256.fullmatch(args.sha256) or digest(args.kit) != args.sha256:
        raise ValueError("kit SHA-256 does not match the digest received through the trusted channel")
    system = platform.system().lower()
    if system not in ("windows", "linux") or platform.machine().lower() not in ("amd64", "x86_64"):
        raise ValueError("this worker kit supports Windows and Linux amd64")
    binary = "grid-worker.exe" if system == "windows" else "grid-worker"
    names = {"kit.json", binary, "image.tar"}
    if args.profile.exists():
        raise ValueError("use a new worker profile")
    bundle = args.bundle
    if ({p.name for p in bundle.iterdir()} != BUNDLE_FILES or any(
        p.is_symlink() or not p.is_file() for p in bundle.iterdir()
    )):
        raise ValueError("expected exactly ca.pem, worker.pem and worker.key in the enrollment bundle")
    docker_check()
    profile = private_dir(args.profile)
    with tempfile.TemporaryDirectory(prefix="install-", dir=profile) as dest, zipfile.ZipFile(args.kit) as archive:
        dest = Path(dest)
        if set(archive.namelist()) != names or len(archive.namelist()) != len(names):
            raise ValueError("unexpected files in worker kit")
        for name in names:
            with archive.open(name) as source, (dest / name).open("xb") as target:
                shutil.copyfileobj(source, target)
        kit = read_json(dest / "kit.json")
        if (kit["format"], kit["os"], kit["arch"], kit["binary"]) != (1, system, "amd64", binary):
            raise ValueError("incorrect kit platform or format")
        for name in (binary, "image.tar"):
            if digest(dest / name) != kit["sha256"][name]:
                raise ValueError("worker kit payload digest mismatch")
        if not kit["image_id"].startswith("sha256:") or not SHA256.fullmatch(kit["image_id"][7:]):
            raise ValueError("invalid workload image pin")
        local_docker("image", "load", "-i", str(dest / "image.tar"))
        if image_pin(KIT_IMAGE) != kit["image_id"]:
            raise ValueError("loaded image differs from worker kit")
        activate_image(kit["image_id"], args.replace_image)
        (dest / binary).chmod(0o700)
        (dest / binary).replace(profile / binary)
        credentials = private_dir(profile / "enrollment")
        for name in BUNDLE_FILES:
            fd = os.open(credentials / name, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
            with os.fdopen(fd, "wb") as target, (bundle / name).open("rb") as source:
                shutil.copyfileobj(source, target)
        write_json(profile / "worker.json", {"binary": binary, "id": args.worker_id,
                   "rpc": args.rpc, "memory": args.memory, "image": kit["image_id"]})
    print("Installed. Start from a foreground terminal when you are ready to participate.")


def operate(args):
    if args.command == "start" and not args.participate:
        raise ValueError("starting this worker requires your explicit --participate consent")
    if args.command == "uninstall" and not args.confirm_stopped_and_revoked:
        raise ValueError("stop participation and revoke this test identity before confirming removal")
    profile = args.profile.absolute()
    if not profile.is_dir() or profile.resolve() != profile:
        raise ValueError("expected the original private profile directory")
    config = read_json(profile / "worker.json")
    binary = "grid-worker.exe" if os.name == "nt" else "grid-worker"
    if config["binary"] != binary or not WORKER_ID.fullmatch(config["id"]):
        raise ValueError("invalid worker profile")
    local = {k: v for k, v in os.environ.items() if not k.upper().startswith(("GRID_", "DOCKER_"))}
    # The worker's cleanup CLI reads its profile configuration but branches
    # before identity generation, controller connection and workload probes.
    local.update(
        GRID_PARTICIPATE="true", GRID_WORKER_ID=config["id"], GRID_RPC_ADDR=config["rpc"],
        GRID_TLS_DIR="enrollment", GRID_WORKER_STATE_DIR=str(profile),
        GRID_EXECUTION_IMAGE_ID=config["image"], GRID_CPU_SLOTS="1",
        GRID_MEMORY_MIB=str(config["memory"]), GRID_MAX_CONCURRENT_TASKS="1",
        GRID_WORKER_PAUSE_FILE="paused", GRID_TELEMETRY_INTERVAL="15s"
    )
    if args.command == "start":
        if args.battery_trial:
            local["GRID_TEST_LOW_BATTERY_FILE"] = "trial-low-battery"
        foreground(str(profile / binary), cwd=profile, env=local)
        return
    run(str(profile / binary), "--cleanup", cwd=profile, env=local)
    if args.command == "uninstall":
        for name in BUNDLE_FILES:
            (profile / "enrollment" / name).unlink(missing_ok=True)
        (profile / binary).unlink()
        (profile / "worker.json").unlink()
        print("Removed the worker and its credential files. The directory, logs and shared Docker image were kept.")


def cli():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--profile", type=Path, required=True)
    sub = parser.add_subparsers(dest="command", required=True)
    add = sub.add_parser("install")
    add.add_argument("kit", type=Path)
    add.add_argument("--sha256", required=True)
    add.add_argument("--bundle", required=True, type=Path)
    add.add_argument("--rpc", required=True)
    add.add_argument("--worker-id", required=True)
    add.add_argument("--memory", type=int, default=128)
    add.add_argument("--replace-image", action="store_true", help="retag after stopping every other GRID worker")
    start = sub.add_parser("start")
    start.add_argument("--participate", action="store_true")
    start.add_argument("--battery-trial", action="store_true")
    sub.add_parser("cleanup")
    sub.add_parser("uninstall").add_argument("--confirm-stopped-and-revoked", action="store_true")
    args = parser.parse_args()
    install(args) if args.command == "install" else operate(args)


if __name__ == "__main__":
    main(cli)
