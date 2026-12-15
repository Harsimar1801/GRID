"""Build Windows and Linux amd64 worker kits and a pinned Linux workload image."""
import argparse
import os
from pathlib import Path
import shutil
import sys
import tempfile
import zipfile

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
from grid_lan import ROOT, KIT_IMAGE, digest, docker_check, image_pin, local_docker, main, run, tool, write_json


def build(destination):
    docker_check()
    destination = destination.absolute()
    destination.mkdir(parents=True)
    with tempfile.TemporaryDirectory(prefix="grid-package-") as temp:
        scratch = Path(temp)
        shutil.copyfile(ROOT / "workloads/lines/Dockerfile", scratch / "Dockerfile")
        env = {**os.environ, "GOOS": "linux", "GOARCH": "amd64", "CGO_ENABLED": "0", "GOAMD64": "v1"}
        run(tool("go"), "mod", "verify", cwd=ROOT)
        run(tool("go"), "build", "-trimpath", "-o", str(scratch / "grid-lines"), "./cmd/grid-lines",
            cwd=ROOT, env=env)
        local_docker("build", "--platform=linux/amd64", "--network=none", "-t", KIT_IMAGE, str(scratch))
        pin = image_pin(KIT_IMAGE)
        image = scratch / "image.tar"
        local_docker("image", "save", "-o", str(image), KIT_IMAGE)
        packages = []
        for system in ("windows", "linux"):
            binary = "grid-worker.exe" if system == "windows" else "grid-worker"
            run(tool("go"), "build", "-trimpath", "-o", str(scratch / binary), "./cmd/worker",
                cwd=ROOT, env={**env, "GOOS": system})
            manifest = {"format": 1, "os": system, "arch": "amd64", "image_id": pin,
                        "binary": binary, "sha256": {binary: digest(scratch / binary), image.name: digest(image)}}
            write_json(scratch / "kit.json", manifest)
            bundle = destination / f"grid-worker-{system}-amd64.zip"
            with zipfile.ZipFile(bundle, "x", zipfile.ZIP_DEFLATED) as archive:
                for name in ("kit.json", binary, image.name):
                    archive.write(scratch / name, name)
            packages.append({**manifest, "package": bundle.name, "package_sha256": digest(bundle)})
        write_json(destination / "checksums.json", packages)
        for package in packages:
            print(package["package_sha256"], package["package"])


def cli():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path, help="new, empty destination path")
    build(parser.parse_args().output)


if __name__ == "__main__":
    main(cli)
