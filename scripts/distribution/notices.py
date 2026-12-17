"""Collect attribution from the local release inputs without copying checkout metadata."""
import json
import os
from pathlib import Path
import subprocess
from zipfile import ZipFile

from windows import ROOT, TOOLS, RELEASE, sha


NOTICE_INPUTS = {
    "preview-webview2-license.txt": "0dcf41516e608bbcb6cdc5229feb7b86fe4a643b85e7df251133c93408fdac73",
    "preview-webview2.nupkg": "56c9f26bdd07916a2d1949fb58a5c7e434dfa1173577dca879206050c4e718db",
}


def licenses(folder):
    return [p for p in sorted(folder.iterdir()) if p.is_file() and p.name.lower().startswith(
        ("license", "licence", "copying", "notice", "unlicense", "ofl"))]


def collect():
    for name, expected in NOTICE_INPUTS.items():
        path = TOOLS / name
        if not path.is_file() or sha(path) != expected:
            raise RuntimeError(f"Missing or altered {name}. See docs/TECHNICAL_PREVIEW_RELEASE.md")
    result = {"README.md": (ROOT / "docs/preview/THIRD_PARTY_NOTICES.md").read_bytes()}
    inventory = ["# Build input inventory", ""]

    def add(heading, name, version, license_id, files, url):
        if not files:
            raise RuntimeError("Missing notices for " + name)
        target = f"{heading}/{name.replace('/', '_')}-{version}"
        inventory.append(f"- {name} {version} · {license_id} · {url}")
        for f in files:
            result[f"{target}/{f.name}.txt"] = f.read_bytes()

    inventory.extend(["", "## Go modules", ""])
    add("go", "go", (TOOLS / "go/VERSION").read_text().splitlines()[0], "BSD",
        [TOOLS / "go/LICENSE"], "https://go.dev/")
    modules = subprocess.check_output([
        "go", "list", "-deps", "-f", "{{with .Module}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}",
        "./cmd/controller", "./cmd/grid-cert", "./cmd/worker", "./cmd/grid-lines",
    ], text=True)
    for row in sorted(set(modules.splitlines())):
        if not row:
            continue
        name, version, folder = row.split("|")
        if name != "grid.local/grid":
            add("go", name, version, "see license", licenses(Path(folder)), f"https://pkg.go.dev/{name}@{version}")

    inventory.extend(["", "## Rust crates", ""])
    crates = json.loads(subprocess.check_output([
        "cargo", "metadata", "--offline", "--locked", "--format-version", "1",
        "--filter-platform", "x86_64-pc-windows-gnu", "--manifest-path", "apps/desktop/Cargo.toml"
    ]))["packages"]
    dirs = {c["name"]: Path(c["manifest_path"]).parent for c in crates}
    for c in crates:
        name, version = c["name"], c["version"]
        if name == "grid-desktop":
            continue
        files = licenses(Path(c["manifest_path"]).parent)
        if not files and name.startswith("webview2-com"):
            files = [TOOLS / "preview-webview2-license.txt"]
        if not files and name in ("alloc-stdlib", "selectors", "winapi-x86_64-pc-windows-gnu"):
            # The split crates inherit their upstream workspace's license.
            sibling = {"alloc-stdlib": "alloc-no-stdlib", "selectors": "cssparser",
                       "winapi-x86_64-pc-windows-gnu": "winapi"}[name]
            files = licenses(dirs[sibling])
        add("rust", name, version, c["license"], files, f"https://crates.io/crates/{name}/{version}")

    inventory.extend(["", "## Interface dependencies", ""])
    for name in ("@fontsource-variable/geist", "lucide-react", "react", "react-dom", "scheduler",
                 "@tauri-apps/api", "next", "styled-jsx", "@swc/helpers"):
        folder = ROOT / "node_modules" / name
        info = json.loads((folder / "package.json").read_bytes())
        add("web", name, info["version"], info["license"], licenses(folder), f"https://www.npmjs.com/package/{name}")
    compiled = ROOT / "node_modules/next/dist/compiled"
    for file in sorted(compiled.rglob("LICENSE*")):
        if file.is_file():
            result["web/next-vendored/" + file.relative_to(compiled).as_posix() + ".txt"] = file.read_bytes()
    result["windows/NSIS-COPYING.txt"] = (Path(os.environ["LOCALAPPDATA"]) / "tauri/NSIS-3.13/COPYING").read_bytes()
    with ZipFile(TOOLS / "preview-webview2.nupkg") as sdk:
        if sdk.read("build/native/x64/WebView2Loader.dll") != (RELEASE / "WebView2Loader.dll").read_bytes():
            raise RuntimeError("WebView2 SDK notice version mismatch")
        for name in ("LICENSE.txt", "NOTICE.txt"):
            result["windows/WebView2-" + name] = sdk.read(name)
    result["INVENTORY.md"] = ("\n".join(inventory) + "\n").encode()
    return result
