"""Assemble a local, allowlisted GitHub prerelease. No GitHub writes."""
import argparse
import hashlib
import io
import json
import os
from pathlib import Path, PurePosixPath
import re
import struct
import subprocess
import tempfile
from zipfile import ZipFile, ZipInfo, ZIP_DEFLATED
import zlib

import notices
from preview import VERSION, release_version, staged
from windows import ROOT, TOOLS, check_content, sha

DOCS = ROOT / "docs/preview"
EXAMPLES = ROOT / "examples"
GUIDES = ("QUICK_START", "INSTALLATION", "WORKLOADS", "TROUBLESHOOTING", "ARCHITECTURE",
          "SECURITY_AND_PRIVACY", "UNINSTALL", "RELEASE_NOTES", "THIRD_PARTY_NOTICES")
PROJECTS = ("python/csv-analysis", "python/text", "python/matrix", "native/c-sum", "native/cpp-dot",
            "java/matrix", "java/prime-count", "build/cmake", "build/maven", "build/gradle",
            "build/go", "build/node")


def release_output(version):
    if version == VERSION:
        return staged(version).parent / "github"
    return staged(version) / "github"


def digest(data):
    return hashlib.sha256(data).hexdigest()


def manifest(files):
    return "".join(f"{digest(data)}  {name}\n" for name, data in sorted(files.items())).encode()


def archive(files):
    buffer = io.BytesIO()
    with ZipFile(buffer, "w") as z:
        for name, data in sorted(files.items()):
            entry = ZipInfo(name, date_time=(2026, 12, 17, 0, 0, 0))
            z.writestr(entry, data, compress_type=ZIP_DEFLATED)
    return buffer.getvalue()


def checker():
    def chunk(tag, content):
        return struct.pack(">I", len(content)) + tag + content + struct.pack(">I", zlib.crc32(tag + content))
    pixels = bytearray()
    for y in range(64):
        pixels.append(0)
        for x in range(64):
            pixels.extend((44, 67, 176) if (x // 8 + y // 8) % 2 else (224, 227, 251))
    header = struct.pack(">IIBBBBB", 64, 64, 8, 2, 0, 0, 0)
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", header) + chunk(b"IDAT", zlib.compress(pixels)) + chunk(b"IEND", b"")


PARALLEL_PROJECTS = ("parallel/python", "parallel/java", "parallel/c", "parallel/cpp")


def examples(tmp, version=VERSION):
    packer = tmp / "grid-project.exe"
    subprocess.run(["go", "build", "-trimpath", "-o", packer, "./cmd/grid-project"], check=True)
    files = {"README.md": (DOCS / "WORKLOADS.md").read_bytes(),
             "data/checker.png": checker(), "data/regions.csv": b"id,region,amount\n1,west,2\n2,east,6\n3,west,4\n",
             "expected/regions-west.csv": b"id,region,amount\n1,west,2\n3,west,4\n",
             "data/regions.jsonl": b'{"id":1,"region":"west"}\n{"id":2,"region":"east"}\n{"id":3,"region":"west"}\n'}
    for name in ("amounts.csv", "words.txt", "matrix.jsonl"):
        files["data/" + name] = (EXAMPLES / "data" / name).read_bytes()
    for name in ("sample.mp4", "resize.json"):
        files["media/" + name] = (EXAMPLES / "video" / name).read_bytes()
    files["science/operations.json"] = (EXAMPLES / "scientific/operations.json").read_bytes()
    projects = PROJECTS
    if version == "0.3.0":
        projects += PARALLEL_PROJECTS
        files["README.md"] = (DOCS / "v0.3.0/WORKLOADS.md").read_bytes()
        files["data/tree.csv"] = b"value\n1\n2\n3\n4\n5\n6\n7\n8\n"
        files["expected/tree-sum.txt"] = b"36\n"
        files["expected/parallel-sum.txt"] = b"50\n"
    for project in projects:
        source = EXAMPLES / project
        target = tmp / (project.replace("/", "-") + ".zip")
        expected = subprocess.check_output([packer, "pack", source, target], text=True).strip()
        if sha(target) != expected:
            raise ValueError("Packer checksum mismatch")
        with ZipFile(target) as z:
            if z.testzip() or json.loads(z.read("grid.json"))["version"] != 1:
                raise ValueError("Invalid example project")
            for entry in z.namelist():
                if z.read(entry) != (source / entry).read_bytes():
                    raise ValueError("Packaged example differs from source")
        files["projects/" + target.name] = target.read_bytes()
    files["SHA256SUMS.txt"] = manifest(files)
    return archive(files)


FORBIDDEN = re.compile(
    rb"-----BEGIN (?:[A-Z0-9]+ )*(?:PRIVATE KEY|CERTIFICATE)-----\r?\n[A-Za-z0-9+/=]{16}"
    rb"|(?:gh[pousr]_|github_pat_)[A-Za-z0-9_]{30,}|AKIA[A-Z0-9]{16}"
    rb"|(?:GRID_TOKEN|GRID_OBJECT_SECRET|POSTGRES_PASSWORD|operator_token)=[A-Za-z0-9_-]{16,}"
    rb"|postgres(?:ql)?://[^/\s:]+:[^/\s@]{6,}@"
    rb"|Bearer (?:[a-fA-F0-9]{64}|eyJ[\w-]+\.[\w-]+\.[\w-]+)"
    rb"|(?:^|[\x00\s\"'])Bearer [A-Za-z0-9_.-]{32,}(?=$|[\x00\s\"'])"
)


def audit(name, data, *, attribution=False):
    path = PurePosixPath(name)
    if path.is_absolute() or ".." in path.parts or "\\" in name or ":" in name:
        raise ValueError("Invalid distribution path")
    if path.suffix.lower() in (".key", ".pem", ".crt", ".p12", ".pfx", ".token", ".log", ".pdb", ".map") or path.name.startswith(".env"):
        raise ValueError(f"Private or debug file in {name}")
    if FORBIDDEN.search(data):
        raise ValueError(f"Credential candidate in {name}")
    folded = data.lower()
    for s in (str(ROOT), ROOT.as_posix(), str(Path.home()), Path.home().as_posix()):
        if any(s.lower().encode(enc) in folded for enc in ("utf8", "utf-16le")):
            raise ValueError(f"Build account or machine path in {name}")
    # Match complete local identifiers. Rust symbols contain fragments of "chars".
    user = os.environ["USERNAME"].lower()
    if len(user) >= 4 and (re.search(rb"(?<![a-z0-9])" + re.escape(user.encode()) + rb"(?![a-z0-9])", folded)
                           or user.encode("utf-16le") in folded):
        raise ValueError(f"Local account identifier in {name}")
    if path.suffix.lower() in (".md", ".json", ".txt", ".csv", ".jsonl", ".py", ".java", ".c", ".cpp") and not attribution:
        if re.search(rb"[\w.+-]+@[\w-]+\.[A-Za-z]{2,}|[A-Za-z]:[\\/]Users[\\/]|(?:10|192\.168)\.\d+\.\d+\.\d+", data):
            raise ValueError(f"Personal data candidate in {name}")
    if path.suffix.lower() == ".zip":
        with ZipFile(io.BytesIO(data)) as z:
            if z.testzip() or len(z.namelist()) != len(set(z.namelist())):
                raise ValueError("Corrupt or duplicate archive members")
            for member in z.namelist():
                audit(member, z.read(member), attribution=attribution)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    release_version(parser)
    args = parser.parse_args()
    version = args.version
    prefix = f"GRID-v{version}-Technical-Preview"
    with tempfile.TemporaryDirectory(dir=TOOLS) as directory:
        tmp = Path(directory)
        guides = {key + ".md": (DOCS / (key + ".md")).read_bytes() for key in GUIDES}
        if version == "0.2.5":
            guides["RELEASE_NOTES.md"] = (DOCS / "v0.2.5/RELEASE_NOTES.md").read_bytes()
            guides["PRIVATE_OVERLAY.md"] = (DOCS / "v0.2.5/PRIVATE_OVERLAY.md").read_bytes()
            guides["INSTALLATION.md"] = (DOCS / "v0.2.5/INSTALLATION.md").read_bytes()
        if version == "0.3.0":
            for key in ("INSTALLATION", "WORKLOADS", "RELEASE_NOTES"):
                guides[key + ".md"] = (DOCS / "v0.3.0" / (key + ".md")).read_bytes()
            guides["PRIVATE_OVERLAY.md"] = (DOCS / "v0.2.5/PRIVATE_OVERLAY.md").read_bytes()
            for name in ("PARALLEL_WORKLOADS", "DISTRIBUTED_BUILD_RENDER", "PROTOTYPE_3_ARCHITECTURE",
                         "PROTOTYPE_3_SECURITY_AUDIT", "VIDEO_WORKLOADS", "SCIENTIFIC_WORKLOADS", "NATIVE_WORKLOADS", "PYTHON_WORKLOADS", "JAVA_WORKLOADS"):
                guides[name + ".md"] = (ROOT / "docs" / (name + ".md")).read_bytes()
        assets = {name: guides[name] for name in ("QUICK_START.md", "RELEASE_NOTES.md")}
        assets[prefix + "-Guide.zip"] = archive(guides)
        assets[prefix + "-Examples.zip"] = examples(tmp, version)
        assets[prefix + "-Third-Party-Notices.zip"] = archive(notices.collect())
        sums = (staged(version) / "SHA256SUMS.txt").read_text().splitlines()
        for role in ("Controller", "Worker"):
            package = staged(version) / f"GRID {role}_{version}_x64-setup.exe"
            if f"{sha(package)}  {package.name}" not in sums:
                raise ValueError(f"Staging hash mismatch for {role}")
            public_name = f"GRID-{role}-v{version}-Technical-Preview-x64-setup.exe"
            assets[public_name] = package.read_bytes()
            folder = tmp / role
            subprocess.run([os.getenv("SEVENZIP", "7z"), "x", package, "-o" + str(folder), "-bso0"], check=True)
            count = 0
            for file in folder.rglob("*"):
                if file.is_file():
                    check_content(file)
                    audit(file.relative_to(folder).as_posix(), file.read_bytes())
                    count += 1
            print(f"Scanned {count} {role} installer members including setup helpers")
        assets["SHA256SUMS.txt"] = manifest(assets)
        for name, data in assets.items():
            audit(name, data, attribution=name.endswith("-Third-Party-Notices.zip"))
        metadata = {"name": f"GRID v{version} Technical Preview", "tag_name": f"v{version}",
                    "draft": True, "prerelease": True, "make_latest": "false",
                    "generate_release_notes": False, "body": assets["RELEASE_NOTES.md"].decode()}
        encoded = json.dumps(metadata, ensure_ascii=False, indent=2).encode()
        audit("release.json", encoded)
        output = release_output(version)
        dest = output / "assets"
        dest.mkdir(parents=True, exist_ok=True)
        if {p.name for p in dest.iterdir()} - assets.keys():
            raise ValueError("Unexpected existing assets in release directory")
        for name, data in assets.items():
            (dest / name).write_bytes(data)
            if sha(dest / name) != digest(data):
                raise RuntimeError("Release copy mismatch")
        (output / "release.json").write_bytes(encoded)
        print(f"Verified {len(assets)} public assets and draft metadata")


if __name__ == "__main__":
    main()
