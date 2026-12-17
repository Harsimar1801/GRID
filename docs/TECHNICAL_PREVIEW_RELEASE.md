# GRID v0.2.0 Technical Preview maintainer checklist

Prepared locally on 2026-12-17. No GitHub release, tag, push or visibility change was made. The candidate comes from the working tree on top of `1933253`. That commit alone cannot reproduce the candidate.

## Release boundary

Only the eight files in `dist/windows/technical-preview/github/assets/` are intended for distribution. The sibling `release.json` is local draft metadata with the full release notes, proposed tag `v0.2.0`, prerelease enabled and latest disabled. It deliberately omits a commit target. Keep the staging directory, internal reports, build logs, Docker state, tools and profiles private.

| Item | Review evidence |
| --- | --- |
| Controller installer | Windows x64, file version 0.2.0, SHA-256 `4e443f73888147324f906d269b3b6e62f6d5afcb9f508e9c4e84173a943a4e7d` |
| Worker installer | Windows x64, file version 0.2.0, SHA-256 `5a32663aaeba519022fe874be7d98a293070cc6ac70d34be32f84896ccea284e` |
| Guide, quick start and notes | Nine guide documents from [preview](preview/RELEASE_NOTES.md), including two also supplied individually |
| Examples | 12 project ZIPs packed by GRID, synthetic inputs, expected CSV, media and scientific examples, embedded checksums |
| Third-party notices | 598 archive entries including the inventory, licenses and acknowledgments. Some transitive build dependencies are included. |
| SHA256SUMS.txt | All seven other downloads. A separate readback verified file hashes, installer equality, archive CRCs, project manifests, the CSV reference, guide equality and draft flags. |

The installers are unsigned. This public version overlaps a private worker version and is lower than the internal 0.2.3 distribution. Check filenames and hashes. Use a fresh Windows account and isolated Docker data. Keep private users on their existing builds. No downgrade or database rollback was validated.

## Checks on this candidate

- Built the current frontends, worker and controller. Compared 32 controller and four worker payload files to build outputs. Verified generated credentials and TLS, local address restrictions, profile reuse and incomplete profile refusal.
- Installed and uninstalled both packages on one Windows development machine using isolated destinations. Tested Docker detection with and without its executable on PATH, local services, dashboard in Chromium, TLS enrollment, opt-in runtime preparation, CSV execution and a separately approved Java matrix job. The CSV artifact and worker identity survived restart. The native worker opened five views without starting participation. Uninstall retained profile data.
- Extracted and scanned 35 controller and ten worker files including setup helpers. Checked distribution paths, build-account identifiers, credential and key patterns, nested archives and draft metadata. Reviewed the synthetic examples. Upstream attribution names and public contacts are intentional. No private controller profile, personal dataset, credential or certificate material was identified. Pattern checks cannot exclude every possible embedded value.
- Clean Windows installation, full interactive controller setup, vendor prerequisite prompts, physical multi-laptop operation and backup restoration remain pending. Only CSV and Java execution were exercised in this installer run. Packaging checks do not establish runtime correctness for the other examples.

## Rebuild on a dedicated Windows host

Use the [Windows packaging prerequisites](WINDOWS_DISTRIBUTION.md) and the locked frontend dependencies. This build used the local Go toolchain in `.tools/go`, the Windows GNU Rust target, Tauri's NSIS 3.13 cache and 7-Zip. Use the same toolchain locations for license collection. Prepare the two additional attribution inputs from their pinned upstream versions. The collector checks both SHA-256 values and checks the SDK loader against the shipped DLL.

```powershell
curl.exe -fL https://raw.githubusercontent.com/wravery/webview2-rs/edc2caf886175ccaebe86078c9cfe1ae2a187328/LICENSE -o .tools/preview-webview2-license.txt
curl.exe -fL https://api.nuget.org/v3-flatcontainer/microsoft.web.webview2/1.0.3800.47/microsoft.web.webview2.1.0.3800.47.nupkg -o .tools/preview-webview2.nupkg
python -m unittest discover -s scripts/distribution -v
python scripts/distribution/preview.py
python scripts/distribution/release.py
```

The builder applies a temporary Tauri version override and restores a pre-existing same-name development installer. Rebuilds can change binary hashes. Repeat the installed smoke on a disposable test account with explicit permission for the pinned JDK image and sample. Set `$jvm` to the reviewed full local image ID and `$browser` to the Chromium executable path.

```powershell
python scripts/distribution/installed.py dist/windows/technical-preview/0.2.0 --workloads --java-image $jvm --browser $browser --native-worker
```

## Before any publication

1. Review the exact source snapshot and history separately. Internal project state and test reports contain machine-specific details. GitHub tag archives would include tracked files outside the asset allowlist. Use a reviewed, sanitized release commit and check tag availability. Set an explicit reviewed commit target before using the draft metadata.
2. Confirm GRID distribution terms with the owner. No top-level GRID license was found. Review third-party notices, redistribution obligations and remaining dependency advisories. Repeat artifact verification after any signing or rebuild and update the checksum manifest.
3. Obtain explicit publication approval. Changing repository visibility requires separate approval. Keep the limitations in the release notes.
