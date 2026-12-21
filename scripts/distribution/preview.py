"""Build the public preview without changing the private desktop version."""
import argparse
import json
import shutil
import tempfile
from pathlib import Path

from windows import ROOT, TOOLS, RELEASE, controller, desktop_build, run, sha, verify


VERSION = "0.2.0"


def release_version(parser):
    parser.add_argument("--version", choices=("0.2.0", "0.2.5", "0.3.0"), default=VERSION)


def staged(version):
    return ROOT / "dist/windows/technical-preview" / version


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    release_version(parser)
    version = parser.parse_args().version
    destination = staged(version)
    TOOLS.mkdir(exist_ok=True)
    destination.mkdir(parents=True, exist_ok=True)
    run("npm.cmd", "run", "build")
    with tempfile.TemporaryDirectory(dir=TOOLS) as directory:
        tmp = Path(directory)
        override = tmp / "preview.json"
        override.write_text(json.dumps({
            "version": version, "bundle": {"windows": {"allowDowngrades": False}}
        }), encoding="utf8")
        bundle = RELEASE / "bundle/nsis" / f"GRID Worker_{version}_x64-setup.exe"
        # An earlier internal development installer shares this output name.
        saved = tmp / "previous.exe"
        if bundle.exists():
            shutil.copy2(bundle, saved)
        try:
            desktop_build(override)
            worker = tmp / bundle.name
            shutil.copyfile(bundle, worker)
        finally:
            if saved.exists():
                shutil.copy2(saved, bundle)
        verify(worker, {name: RELEASE / name for name in (
            "grid-worker.exe", "grid-desktop.exe", "grid-lines", "WebView2Loader.dll")}, tmp)
        for src, name in [("controller", "controller"), ("grid-cert", "cert")]:
            run("go", "build", "-trimpath", "-ldflags=-s -w", "-o",
                tmp / f"dist-{name}.exe", "./cmd/" + src)
        manager = controller(tmp, version, binaries=tmp)
        sums = []
        for package in (manager, worker):
            target = destination / package.name
            shutil.copyfile(package, target)
            if sha(package) != sha(target):
                raise RuntimeError("Installer staging mismatch")
            sums.append(f"{sha(target)}  {target.name}\n")
        (destination / "SHA256SUMS.txt").write_text("".join(sums), encoding="ascii")
        print("".join(sums))


if __name__ == "__main__":
    main()
