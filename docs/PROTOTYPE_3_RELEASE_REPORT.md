# GRID v0.3.0 Technical Preview release review

The candidate uses per-user Windows x64 NSIS packages. Published v0.2.0 and v0.2.5 remain separate prereleases. The release target is the local review snapshot on `codex/release-v0.3.0`, based on the Prototype 3 development branch. The draft metadata identifies the exact commit. The public website uses a static export and the pending-download mode until the GitHub release and uploaded bytes have been verified.

## Integration evidence

| Requirement | Evidence and scope |
| --- | --- |
| Distributed datasets and DAG dependency order | Phase 63 `TestApplicationTree` passed under the race detector with independent local worker identities, seven tasks, checkpoint restoration, deterministic sum 36 and all dependencies ordered. |
| Distributed video and image processing | Phase 64 `TestDistributedVideo` and `TestAdaptiveImageBatches` passed on the same host. Included ordered media, compatibility and output checks. |
| Distributed compilation, linking and Blender | Phase 65 native and Blender race integration passed. The linked executable returned 32 and the distributed frame ZIP matched the whole render. Local CPU Blender image only. |
| Scientific computing | Phase 66 verified matrix blocks, integration sweep and checkpointed Monte Carlo against references. Phase 67 verified adaptive matrix output and two concurrent Monte Carlo DAGs through worker loss and controller restart. |
| Python, Java, C and C++ | Phase 67 full approved project race run passed after scalar dependency projection. All four aggregates were 50 with verified downloads. The dependent Python task resumed by retry while its two predecessors remained committed. |
| Recovery and artifact integrity | Phase 67 rejected undeclared edges, cross-job reads, corruption, incorrect aggregates, stale attempts and forged simulation counts. The combined restart run failed in Docker cache cleanup after result checks. The unchanged restart test passed separately including teardown. |
| LAN and private overlay | Reused local certificate and source-bound enrollment evidence. Phase 68 reran the relevant Go packages. Physical LAN, real tailnet peers and deployed WAN behavior remain pending. |

Phase 65 to 67 logs were inspected alongside their reports. Execution tests used separately authenticated agents and real Docker workloads on one development PC. Hardware differences and network conditions in targeted tests were simulated. See [previous evidence](PROTOTYPE_3_STATE.md), [security audit](PROTOTYPE_3_SECURITY_AUDIT.md) and [Phase 64 media limits](VIDEO_WORKLOADS.md).

## Candidate artifacts and checks

Staging is under `dist/windows/technical-preview/0.3.0/github/`. Upload the eight allowlisted files under `assets/`. The folder also holds local GitHub draft metadata. The payload verifier extracted and compared 32 controller and four worker application files against the build outputs. The distribution scan covered 35 controller and 10 worker entries including installer helpers, plus the guide and example archives. Both installers reported `NotSigned`. The example archive contains 16 GRID-packed project ZIPs, including four explicit parallel project plans, synthetic inputs, reference outputs and checksums.

| Installer | SHA-256 |
| --- | --- |
| GRID-Controller-v0.3.0-Technical-Preview-x64-setup.exe | `d0430fad9b58b74a8c6902357da4c4c67d2b1a8c9377a7eb66eda7d00d4db92c` |
| GRID-Worker-v0.3.0-Technical-Preview-x64-setup.exe | `cfbee39e0594109dbd82b9aea2d5f6bcc4b920f6df6a351534823009d1997a9f` |

The first installed workload run hit a Windows TCP reservation on port 56379. The installer now stages a loopback Redis binding with a Docker-assigned port. The manager validates the binding and passes it to the controller process. It leaves saved configuration, service project names, Docker volumes and passwords intact. The controller-only repack reused the worker installer, Go controller, certificate tool and dashboard bytes. The upgrade removes specific dashboard files from v0.2.0 and v0.2.5 and uses nonrecursive directory cleanup. The installed database and object store still require their documented fixed local ports.

The fresh run passed both actual NSIS installs, dependency detection, bundled dashboard rendering, TLS pairing, CSV filtering and matching artifact download, Java compilation and artifact verification, restart, native worker first-launch checks and both uninstalls. The v0.2.5 full upgrade preserved the original CSV bytes and checksum and verified the existing enrolled worker identity after restart with v0.3.0. The direct v0.2.0 upgrade passed installation, private-profile retention and directory and registry cleanup. Its Phase 68 run did not migrate live workload data. All three runs returned zero on one Windows development computer with Docker Desktop and WebView2 installed.

Browser verification covered dataset submission, approved project and video submission, distributed native and scientific submission, Blender frame progress and output, Python graph progress and its aggregate, cancellation and checksum errors. The first console run passed 10 of 11. One page-navigation timeout passed on a focused rerun along with the two new submission tests. The static site passed six Chromium tests and two release integrity tests. The final candidate's local download check served and rehashed all eight files. The final pending export exposed zero installer downloads and returned 404 for private routes. No public deployment was exercised. The authenticated GitHub preflight confirmed both old prereleases and no v0.3.0 tag.

```powershell
npm.cmd ci
python -u scripts/distribution/preview.py --version 0.3.0
python -u scripts/distribution/release.py --version 0.3.0
python scripts/distribution/verify_public.py --version 0.3.0
python -m unittest discover -s scripts/distribution -v
docker compose config -q
go vet ./...
go mod verify
go test -race -count=1 -v ./cmd/grid ./internal/config ./internal/pairing ./internal/tailnet ./internal/transport ./internal/projectbundle
npm.cmd run lint
npm.cmd run lint:site
npm.cmd test -w apps/web -- console-p2.spec.ts
Push-Location apps/web
node ../../node_modules/playwright/cli.js test console-p2.spec.ts --grep 'Phase 68|reuses the submission key'
Pop-Location
npm.cmd run build:site
npm.cmd run test:site
git diff --check
```

For the installer test, use an account without a GRID install, free local ports, reviewed local images, Docker Desktop and Chrome. On this host the v0.2.5 baseline uses a temporary Redis binding because Windows reserved the old fixed port. The upgrade test replaces the legacy Compose definition with the v0.3.0 package definition on the same disposable project and volumes.

```powershell
$release = 'dist/windows/technical-preview/0.3.0'
$jdk = docker image inspect -f '{{.Id}}' grid-java:dev
$chrome = 'C:\Program Files\Google\Chrome\Application\chrome.exe'
python -u scripts/distribution/installed.py $release --workloads --java-image $jdk --browser $chrome --native-worker
python -u scripts/distribution/installed.py $release --upgrade-from dist/windows/technical-preview/0.2.5 --workloads --legacy-redis-autobind
python -u scripts/distribution/installed.py $release --upgrade-from dist/windows/technical-preview/0.2.0
```

The local logs use the `.tools/p68-*` prefix. The earlier workload integration and benchmark suites were reused. No installer rebuild was used for the worker after the first verified package.

## Original release checklist

1. Review the exact tagged source snapshot and the owner's GRID distribution terms. The source archive is separate from the eight allowlisted release files. The reviewed branch and tag should point to the same commit.
2. After explicit publication approval, create a GitHub draft prerelease from that commit. Upload only the eight files in the staged assets folder. Verify the remote draft asset names, sizes and digests before making it public. Preserve both previous tags and assets.
3. Run `python scripts/distribution/verify_public.py --version 0.3.0 --published` to download and rehash the public files. Enable `GRID_SITE_DOWNLOADS=github` only after that check. The website build also verifies GitHub metadata and asset digests.
4. Deploy the static site to an authorized free project with root `apps/website`, build command `npm run build` and output `out`. Supply the approved public origin via `GRID_SITE_URL`. Verify direct navigation, security headers, GitHub download URLs and that cluster API routes return 404. A development branch release does not require a merge. Any merge needs separate approval.

## Limitations

Clean-machine installation, physical multi-device execution, physical CUDA, formal isolation guarantees, hard power-loss recovery and full backup restoration remain pending. The old public releases remain available on GitHub. Whole and distributed execution times depend on the workload and device. No performance promise or automatic parallelization of arbitrary programs is included.

## Publication verification

The owner approved publication of the archived installer source and all eight assets. The GitHub prerelease tag points to 28a7252cad5dde327719100c32d9be56135825db. The development milestone differs in the video integration fixture deadline, website, documentation and packaging scripts. Its production controller and worker code match the archived release source. The release branch enables direct download links after GitHub verification. The previous two prereleases remain available.

- Verified the eight staged files with `python scripts/distribution/verify_public.py --version 0.3.0`. Rechecked 35 controller and 10 worker installer files with 7-Zip and the existing payload safety checks. Verified the 16 archived project manifests and four custom DAG plans. Authenticode reported both installers unsigned. Reused the tested installer bytes and existing workload, upgrade and uninstall results. A fresh Windows machine and physical LAN/WAN remain unverified.
- `python -m unittest discover -s scripts/distribution -v` passed six tests. `npm.cmd ci` installed frozen dependencies and reported zero advisories. `npm.cmd run build:site` passed in pending mode from the isolated release checkout.
- The GitHub release-by-tag endpoint returned 404 while the release was in draft. The authenticated, ID-based release endpoint returned the expected source and eight assets. Every reported size and digest matched before publication.
- `git ls-remote --tags origin refs/tags/v0.3.0` matched the reviewed source. `python scripts/distribution/verify_public.py --version 0.3.0 --published` downloaded and hashed all eight public files successfully.

- Built the download-enabled static export with `VERCEL=1` and verified site lint. The first HTML assertion expected eight direct links. The page intentionally shows six and links to the complete GitHub prerelease, which also hosts the two Markdown files. The existing Chromium download test confirmed the six-link inventory. The private-route and header test passed.
- Vercel preview for 6a7149c passed the hosted version and download checks. The owner signed in after the CLI and browser prompted for login. Verified the existing project was on Hobby and promoted that commit from the release branch. The first production probe was early while Vercel was building. Once the domain switched, public HTTP checks returned 200 for all nine v0.3.0 pages and 404 for /api/, /api/v1/workers, /healthz and /dashboard/. The downloads page matched the exact six direct GitHub URLs and retained the previous prerelease link. Content-Security-Policy and X-Content-Type-Options were present. The main branch and older prereleases were preserved.

[GitHub prerelease](https://github.com/Harsimar1801/GRID/releases/tag/v0.3.0) · [Production downloads](https://grid-sable-one.vercel.app/downloads/) · [Vercel production build](https://vercel.com/harsimar1801s-projects/grid/7LmhUpbk5ppZ4WU1EWwinVaGNAPc)
