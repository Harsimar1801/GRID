"""Build and verify both per-user Windows installers from the repository root."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile


ROOT = Path(__file__).resolve().parents[2]
APP = ROOT / "apps/controller"
DESKTOP = ROOT / "apps/desktop"
TOOLS = ROOT / ".tools"
RELEASE = DESKTOP / "target/release"


def run(*args, env=None):
    subprocess.run(args, cwd=ROOT, check=True, env=env)


def sha(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def desktop_build(config=None):
    env = os.environ.copy()
    flags = env.pop("CARGO_ENCODED_RUSTFLAGS", "").split("\x1f")
    if flags == [""]:
        flags = env.pop("RUSTFLAGS", "").split()
    remap = {str(ROOT), ROOT.as_posix()}
    flags.extend(f"--remap-path-prefix={path}=/grid-build" for path in sorted(remap))
    env["CARGO_ENCODED_RUSTFLAGS"] = "\x1f".join(flags)
    extra = ["--config", str(config)] if config else []
    run("npm.cmd", "run", "desktop", "--", "build", *extra, env=env)


def check_content(path):
    data = path.read_bytes()
    paths = {str(ROOT), ROOT.as_posix(), str(Path.home()), Path.home().as_posix()}
    folded = data.lower()
    for name in paths:
        if any(name.lower().encode(encoding) in folded for encoding in ("utf-8", "utf-16le")):
            raise RuntimeError(f"Build machine path in {path.name}")
    if re.search(rb"-----BEGIN (?:[A-Z]+ )?PRIVATE KEY-----\r?\n[A-Za-z0-9+/=]{16}", data):
        raise RuntimeError(f"Private key material in {path.name}")


def verify(bundle, expected, scratch):
    folder = scratch / bundle.stem
    run(os.getenv("SEVENZIP", "7z"), "x", bundle, "-o" + str(folder), "-bso0")
    plugins = {
        "modern-wizard.bmp", "nsDialogs.dll", "System.dll",
        "StartMenu.dll", "NSISdl.dll", "nsis_tauri_utils.dll",
    }
    extracted = set()
    for path in folder.rglob("*"):
        if path.is_file():
            rel = path.relative_to(folder)
            if rel.parts[0] == "$PLUGINSDIR" and len(rel.parts) == 2 and rel.name in plugins:
                continue
            extracted.add(str(rel))
            check_content(path)
    if extracted != set(expected):
        raise RuntimeError("Unexpected installer payload inventory")
    for name, source in expected.items():
        reference = source.read_bytes()
        if name == "grid-desktop.exe":
            # Tauri marks the bundled executable as NSIS, then restores
            # the unbundled release binary. Only that exact marker may differ.
            marker = b"__TAURI_BUNDLE_TYPE_VAR_UNK"
            if reference.count(marker) != 1:
                raise RuntimeError("Unexpected Tauri bundle marker")
            reference = reference.replace(marker, b"__TAURI_BUNDLE_TYPE_VAR_NSS")
        if sha(folder / name) != hashlib.sha256(reference).hexdigest():
            raise RuntimeError(f"Payload mismatch: {name}")
    print(f"Verified {len(expected)} files inside {bundle.name}", flush=True)


def controller(tmp, version, binaries=TOOLS):
    src = tmp / "payload"
    src.mkdir()
    icon = DESKTOP / "icons/icon.ico"
    csc = Path(os.environ["WINDIR"]) / "Microsoft.NET/Framework64/v4.0.30319/csc.exe"
    flags = (csc, "/nologo", "/platform:x64")
    shutil.copyfile(binaries / "dist-cert.exe", tmp / "grid-cert.exe")
    # Docker assigns a free loopback port for the installed Redis service.
    # The developer stack retains its original port and environment defaults.
    compose = (ROOT / "compose.yaml").read_text(encoding="utf8")
    fixed_redis = '"127.0.0.1:56379:6379"'
    if compose.count(fixed_redis) != 1:
        raise RuntimeError("Expected a single developer Redis binding")
    (tmp / "compose.yaml").write_text(compose.replace(fixed_redis, '"127.0.0.1::6379"'), encoding="utf8")
    run(*flags, "/main:ProfileTests", "/out:" + str(tmp / "profile-tests.exe"),
        APP / "Profile.cs", APP / "Manager.cs", APP / "ProfileTests.cs")
    run(tmp / "profile-tests.exe")
    run(*flags, "/target:winexe", "/win32icon:" + str(icon),
        "/out:" + str(src / "GRID Controller.exe"), APP / "Profile.cs", APP / "Manager.cs")
    shutil.copyfile(tmp / "grid-cert.exe", src / "grid-cert.exe")
    shutil.copyfile(binaries / "dist-controller.exe", src / "controller.exe")
    shutil.copy(tmp / "compose.yaml", src)
    shutil.copy(APP / "Guide.txt", src)
    shutil.copytree(ROOT / "apps/web/out", src / "dashboard")
    if not (src / "dashboard/index.html").is_file():
        raise RuntimeError("Missing dashboard export")
    # The uninstaller owns only these files, never the private profile.
    files, directories = {}, []
    for path in sorted(src.rglob("*")):
        name = str(path.relative_to(src))
        if not re.fullmatch(r"[\w. /\\-]+", name):
            raise ValueError("Unexpected NSIS filename")
        if path.is_dir():
            directories.append(name)
        elif not name.startswith("dashboard\\") or (
            path.suffix.lower() in {".txt", ".js", ".html", ".css", ".woff2", ".svg"}
            and not any(part.startswith(".") for part in path.relative_to(src).parts)
        ):
            files[name] = path
        else:
            raise ValueError(f"Unexpected payload {name}")
    manifest = tmp / "remove.nsh"
    manifest.write_text("".join(f'Delete "$INSTDIR\\{n}"\n' for n in files) +
                        "".join(f'RMDir "$INSTDIR\\{n}"\n' for n in reversed(directories)), encoding="utf8")
    output = tmp / f"GRID Controller_{version}_x64-setup.exe"
    compiler = Path(os.environ["LOCALAPPDATA"]) / "tauri/NSIS-3.13/makensis.exe"
    run(os.getenv("MAKENSIS", compiler), "/V2", f"/DOUTPUT={output}", f"/DICONFILE={icon}",
        f"/DVERSION={version}", f"/DPAYLOAD={src}", f"/DREMOVEFILES={manifest}",
        f"/DCLEANLEGACY={APP / 'legacy-dashboard.nsh'}", APP / "installer.nsi")
    verify(output, files, tmp)
    return output


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--reuse-builds", action="store_true",
                        help="Packaging retries only. Requires already built Go, Tauri and web outputs.")
    parser.add_argument("--desktop-only", action="store_true", help="Build the worker with release path remapping.")
    args = parser.parse_args()
    version = json.loads((DESKTOP / "tauri.conf.json").read_text(encoding="utf-8-sig"))["version"]
    if not re.fullmatch(r"\d+\.\d+\.\d+", version):
        raise ValueError("Invalid distribution version")
    TOOLS.mkdir(exist_ok=True)
    if args.desktop_only:
        desktop_build()
        return
    if not args.reuse_builds:
        run("npm.cmd", "run", "build")
        desktop_build()
        for src, name in [("controller", "controller"), ("grid-cert", "cert")]:
            run("go", "build", "-trimpath", "-o", TOOLS / f"dist-{name}.exe", "./cmd/" + src)
    worker = RELEASE / "bundle/nsis" / f"GRID Worker_{version}_x64-setup.exe"
    out = ROOT / "dist/windows" / version
    with tempfile.TemporaryDirectory(dir=TOOLS) as scratch:
        tmp = Path(scratch)
        verify(worker, {n: RELEASE / n for n in (
            "grid-worker.exe", "grid-desktop.exe", "grid-lines", "WebView2Loader.dll")}, tmp)
        manager = controller(tmp, version)
        out.mkdir(parents=True, exist_ok=True)
        sums = []
        for bundle in (manager, worker):
            target = out / bundle.name
            shutil.copyfile(bundle, target)
            if sha(target) != sha(bundle):
                raise RuntimeError("Installer copy failed")
            sums.append(f"{sha(target)}  {target.name}\n")
        (out / "SHA256SUMS.txt").write_text("".join(sums), encoding="ascii")
        print(out, *sums, sep="\n")


if __name__ == "__main__":
    main()
