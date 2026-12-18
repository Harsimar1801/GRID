# GRID v0.2.5 Technical Preview release review

The eight candidate assets and local GitHub prerelease metadata are under `dist/windows/technical-preview/0.2.5/github/`. Distribute only the files in its `assets` directory. The controller and worker are unsigned Windows x64 NSIS installers. The public v0.2.0 tag and its existing downloads are separate. The site continues to link to that release while v0.2.5 awaits approval.

| Release installer | SHA-256 |
| --- | --- |
| GRID-Controller-v0.2.5-Technical-Preview-x64-setup.exe | `ba6e25c1a13dde513e113da10c701ce76c8fbf1505e1a8a689e0057f6543fe79` |
| GRID-Worker-v0.2.5-Technical-Preview-x64-setup.exe | `d38c2e3fd9970dc50d8e93075052f32e7c884cf78b708ecfd08d9cad4bf24dba` |

The other assets are the guide, 12 example projects with synthetic datasets and a reference CSV, third-party notices, the quick start, release notes, and the checksum manifest. The examples were generated with GRID's packer and compared with their checked-in inputs. The release audit extracted and scanned 35 controller and ten worker entries, including setup helpers, and scanned the nested archives and metadata. The checks look for unexpected files, credentials, certificates, local paths and personal data patterns.

## Verification

| Area | Outcome and environment |
| --- | --- |
| Private overlay and secure enrollment | Passed Go tests for the overlay address selection, peer authorization, TLS certificate addressing, worker certificate requirements, operator RPC denial and exact-source one-time pairing. The tests simulate overlay addresses and use TLS over loopback. |
| Prototype 1 | The installed controller and worker filtered the sample CSV in Docker. The downloaded CSV matched the expected rows and SHA-256. The result remained downloadable after restart. |
| Prototype 2 | The installed worker completed reviewed Java approval, compilation and execution. The matrix example returned the reference value 32. The JAR contained the expected class and matched its manifest and checksum. |
| Compatibility | Fresh application installation on a development PC, dependency detection, loopback TLS enrollment, readiness, installed dashboard rendering, stopped first launch, uninstall and profile retention passed. An isolated workload upgrade from v0.2.0 preserved the CSV artifact and existing TLS worker identity. The final installers passed a separate upgrade and uninstall regression. Prototype 1 and Prototype 2 both exercised the packaged loopback path. |
| Failure recovery | Reused the preceding phase results for the same controller and worker application changes. A real loopback TCP connection was dropped for 220 ms and the worker resumed at a nonzero offset, preserving one registration and one claim and checking all 100,000 lines. Related tests covered lease expiry, stale input rejection, checkpoint recovery, interrupted runtime input, controller restart and artifact corruption. |
| Website | Static builds passed in local and pending modes. Local mode passed two integrity tests and six Chromium cases, including download bytes, accessibility and responsive layout. The pending export passed download gating and private-route isolation. |
| Physical WAN | **Pending.** This host has no Tailscale client and a second authorized device was unavailable for a real two-network trial. Real tailnet grants, relay behavior, live overlay enrollment and workload execution remain unverified. |

The fresh install ran on one Windows development machine with Docker Desktop, PostgreSQL, Redis, SeaweedFS, WebView2 and Chromium. Prototype 2 runtime coverage for these installer bytes is Java. The preceding source-level regression run also exercised FFmpeg. Clean Windows, all runtime images on the packaged build, physical multi-laptop testing and backup restoration remain pending.

## Reproduce the checks

```powershell
python scripts/distribution/preview.py --version 0.2.5
python scripts/distribution/release.py --version 0.2.5
python scripts/distribution/verify_public.py --version 0.2.5
python scripts/distribution/verify_public.py --version 0.2.0
python -m unittest discover -s scripts/distribution -v
go test -count=1 ./internal/tailnet ./internal/config ./internal/pairing ./internal/transport -run 'Tailscale|Overlay|LAN|Scope'
python scripts/distribution/installed.py dist/windows/technical-preview/0.2.5 --workloads --java-image $jdkImage --browser $chromium --native-worker
python scripts/distribution/installed.py dist/windows/technical-preview/0.2.5 --upgrade-from dist/windows/technical-preview/0.2.0 --workloads
python scripts/distribution/installed.py dist/windows/technical-preview/0.2.5 --upgrade-from dist/windows/technical-preview/0.2.0
npm run lint:site
$env:GRID_SITE_PREVIEW_PORT = '13100'
$env:GRID_SITE_DOWNLOADS = 'local'
npm run build:site
npm run test:site
$env:GRID_SITE_DOWNLOADS = 'pending'
npm run build:site
npm exec -w apps/website -- playwright test --grep 'download links and hashes|private route isolation'
```

Set `$jdkImage` to the local SHA-256 image ID for the reviewed Java runtime and `$chromium` to an installed Chromium executable. Use an idle test account and the prerequisites in the Windows distribution guide. The installed test creates and removes a disposable Compose project. The active user profiles are checked for retention. The website first hit an existing loopback preview on port 3100, so the tests used the configurable port 13100. The first upgrade run preserved the workload and identity but exposed three obsolete dashboard manifests that prevented clean uninstallation. A focused reproduction found a second empty build directory after those files were removed. The final controller installer removes the three files and both known empty directories before copying the new dashboard. The installer-only upgrade and uninstall regression passed with both final packages. The previously exercised controller, certificate tool and dashboard payloads were reused byte-for-byte. The worker installer was reused unchanged.

## Publication

Use the local source snapshot on `codex/release-v0.2.5` and the commit target in the staged metadata. Review the staged notes and checksum manifest. Create the prerelease against the approved source and upload the eight staged files. The approved public site can use `GRID_SITE_DOWNLOADS=github` only after the GitHub files verify by digest. Preserve the existing v0.2.0 tag and assets. Use the [private overlay trial](TAILSCALE_PRIVATE_TRIAL.md) for the pending physical verification.
