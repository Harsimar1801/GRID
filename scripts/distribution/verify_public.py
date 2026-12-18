"""Verify staged release files and, optionally, the public GitHub downloads."""

import argparse
from hashlib import sha256
import json
from urllib.error import HTTPError, URLError
from urllib.request import Request, urlopen

from preview import release_version
from release import ROOT, release_output

REPOSITORY = "Harsimar1801/GRID"


def verify_file(name, data, expected):
    if len(data) != expected["bytes"] or sha256(data).hexdigest() != expected["sha256"]:
        raise ValueError(f"Size or SHA-256 mismatch for {name}")


def fetch(url, limit):
    request = Request(url, headers={"User-Agent": "GRID-public-release-check"})
    with urlopen(request, timeout=30) as response:
        return response.read(limit + 1)


def verify_published(expected, version):
    tag = f"v{version}"
    release = json.loads(fetch(f"https://api.github.com/repos/{REPOSITORY}/releases/tags/{tag}", 1024**2))
    if release["tag_name"] != tag or release["draft"] or not release["prerelease"]:
        raise ValueError("Unexpected public release metadata")
    remote = {asset["name"]: asset for asset in release["assets"]}
    if len(remote) != len(release["assets"]) or set(remote) != set(expected):
        raise ValueError("Unexpected public asset inventory")
    for name, info in expected.items():
        url = f"https://github.com/{REPOSITORY}/releases/download/{tag}/{name}"
        if remote[name]["browser_download_url"] != url:
            raise ValueError(f"Unexpected public URL for {name}")
        verify_file(name, fetch(url, info["bytes"]), info)
        print(f"Verified public bytes for {name}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--published", action="store_true", help="Download all public assets from GitHub without credentials")
    release_version(parser)
    args = parser.parse_args()
    output = release_output(args.version)
    catalog = ROOT / "apps/website"
    release = json.loads((catalog / "release.json").read_bytes())
    inventory = "assets.json" if release["tag"] == f"v{args.version}" else f"assets-v{args.version}.json"
    expected = json.loads((catalog / inventory).read_bytes())
    folder = output / "assets"
    if {p.name for p in folder.iterdir()} != set(expected):
        raise ValueError("Unexpected staged asset inventory")
    for name, info in expected.items():
        verify_file(name, (folder / name).read_bytes(), info)
    sums = [f'{info["sha256"]}  {name}' for name, info in expected.items() if name != "SHA256SUMS.txt"]
    if sorted(sums) != sorted((folder / "SHA256SUMS.txt").read_text().splitlines()):
        raise ValueError("Checksum manifest disagrees with the website")
    draft = json.loads((output / "release.json").read_bytes())
    if (draft["tag_name"], draft["draft"], draft["prerelease"], draft["make_latest"]) != (
        f"v{args.version}", True, True, "false"
    ) or draft["body"] != (folder / "RELEASE_NOTES.md").read_bytes().decode("utf8"):
        raise ValueError("Unexpected staged draft metadata")
    print(f"Verified {len(expected)} staged files, checksum manifest and draft metadata")
    if args.published:
        try:
            verify_published(expected, args.version)
        except HTTPError as error:
            parser.exit(1, f"GitHub returned HTTP {error.code} for {error.url}\n")
        except URLError as error:
            parser.exit(1, f"GitHub request failed: {error.reason}\n")


if __name__ == "__main__":
    main()
