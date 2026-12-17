# GRID Windows installation verification

**Test environment.** Windows 11 Home x64 on one development computer, under its existing non-elevated Windows account. Windows Sandbox was unavailable and no separate clean VM or physical peer was available. The NSIS smoke tests used new temporary installation directories and real per-user install and uninstall registration. Existing private profiles were checked for unchanged certificate, configuration and identity files. These results are **isolated local verification**.

## Findings and packaging changes

- **Build-machine paths in the v0.2.2 worker.** The extracted Tauri executable included 680 occurrences of the checkout path. These were compiled strings, with no observed dependency on files at that location. The release build now passes Rust path remapping flags via `CARGO_ENCODED_RUSTFLAGS`. The distribution verifier rejects local checkout or account paths in both UTF-8 and UTF-16LE. Rebuilt the Windows release as v0.2.3.
- **Incomplete payload inventory check.** The previous check hashed expected files but accepted extra extracted entries. The verifier now compares the complete file inventory, allowing only known NSIS installer helpers outside the application payload. Dashboard staging restricts names and file types and excludes hidden files. The scan also rejects recognizable PEM private-key material.

The controller packages only its manager, Go server and certificate tool, static dashboard, Compose definition and guide. The worker packages its desktop binary, Go sidecar, dataset processor and WebView2 loader. The reviewed payloads contained no local configuration, private keys, live operator tokens, personal CSV or ZIP datasets, logs, PDBs or source maps. The compiled Go sidecars contain the public development token placeholder, which the controller configuration resolves to a locally generated credential. This inventory and pattern scan checks the actual artifacts and has the usual limits of a static scan.

The v0.2.3 section-table check found standard embedded Go DWARF sections in the controller, certificate tool, worker and dataset processor. Their build paths passed the remapping scan. The Tauri release binary had no debug sections. Both installers returned `NotSigned` from Windows Authenticode verification.

| v0.2.3 installer | SHA-256 |
| --- | --- |
| GRID Controller_0.2.3_x64-setup.exe | `9f21cf850d00fd6852b0e4301970b3ac1194bec955d314f8f1713d6f0b644a1f` |
| GRID Worker_0.2.3_x64-setup.exe | `e59b0ede6443a63f8554afade6b555bdd634b1fea5934f374c06e17897df7cc8` |

## Local verification matrix

| Requirement | Evidence and scope |
| --- | --- |
| Fresh installation | Both v0.2.2 and v0.2.3 NSIS installers ran with fresh, isolated destinations and registered the intended version in the current account. |
| Missing prerequisites | Installed worker reported Docker missing with a minimal system PATH and ready when the Linux Docker CLI was present. Before Docker started, the Docker API named pipe was unavailable. WebView2 was already installed. |
| First-launch setup | Controller manager construction and staged local profile tests passed. The installed v0.2.3 worker opened its native setup wizard and rendered all five tested views with participation off. No Go worker child was started. Six desktop browser tests also covered the consent flows with a simulated native bridge. |
| Local credentials | The packaged issuer created a disposable CA, TLS leaf and operator token. The manager’s profile test created independent database and storage secrets and refused to replace existing or incomplete profiles. |
| Controller startup and dashboard | The installed server started with PostgreSQL 17, Redis and SeaweedFS using the installed Compose definition. Readiness, object storage checks and Chromium rendering of the bundled dashboard passed. |
| Worker pairing | The installed worker redeemed a one-time code with verified TLS on loopback. Pairing completed before the explicit start used for test workloads. |
| Dataset execution | The installed agent prepared its bundled CPU runtime and executed a three-partition CSV filter. The final ordered CSV matched the expected two records exactly, and its SHA-256 matched the response checksum. |
| Java execution | Approved the exact checked-in Java matrix project and pinned local JDK image on the isolated controller and worker. Both versions compiled and ran the project. Both stage exit codes were zero, stdout matched `32\n`, and the compiled JAR contained the expected class. After upgrade, the direct download and the manifest entry returned identical JAR bytes and checksums. |
| Application restart | A new controller process read the existing worker registration and returned the same committed CSV bytes and digest. A restarted worker verified its existing TLS identity. |
| Upgrade and data preservation | Installed v0.2.3 over v0.2.2 with the apps stopped. Both registrations changed to v0.2.3. The same disposable PostgreSQL and object-store volumes returned the saved CSV with the original SHA-256. The existing worker certificate still authenticated. |
| Uninstallation | Actual NSIS uninstallers removed the install directories and application registrations. Existing private profile files matched their pre-test hashes. No automatic startup was added. |

The workload test used only Windows system commands and Docker on the application PATH. Python drove the test, and Go, Node.js and Rust were used for development checks. The apps ran from temporary install directories outside the repository. Docker Desktop, a supported Linux backend, .NET Framework and WebView2 remain external prerequisites. The Java test requires an independently approved JDK image.

## Reproducing the verification

- `python scripts/distribution/windows.py --desktop-only` and `python scripts/distribution/windows.py --reuse-builds` built and verified the revised release. The packaging check used `GRID_DIST_TEST_COMPOSE=1`.
- `python scripts/distribution/smoke.py --postgres-bin "C:\Program Files\PostgreSQL\18\bin"` verified the original artifacts with a fresh native database, pairing, restart and revocation before the release version was bumped.
- `python scripts/distribution/installed.py dist/windows/0.2.2 --workloads --java-image $jvm` verified the original installation path using the full local JDK image ID. The first run encountered an intermittent Docker readiness result during concurrent build work. The next run reached pairing and runtime preparation but timed out during dataset execution. The completed run continuously drained the worker’s log pipe and allowed more time for container startup. The workload and production security settings stayed the same.
- `python scripts/distribution/installed.py dist/windows/0.2.3 --upgrade-from dist/windows/0.2.2 --workloads --java-image $jvm --browser "C:\Program Files\Google\Chrome\Application\chrome.exe" --native-worker` exercised the transfer between releases. The first upgrade rehearsal hit a test URL mismatch because the managed artifact endpoint expects a manifest entry ID. The revised driver verifies both the filename-based download and the manifest entry download.
- `go vet ./...`, `go test -p 3 ./...`, `npm run test:desktop`, and `docker compose config -q` passed. The default Go suite retains fixture-gated integration skips. Actual installed dataset and Java results come from the separate disposable Compose run.
- `python -m unittest discover -s scripts/distribution -v` passed both verifier cases. Tested rejection of extra files, machine paths and recognizable private-key data. Independent file hashes matched the manifest.

The Windows driver requires an idle account with no installed GRID applications and no GRID login entry. It temporarily creates standard per-user installer registration, checks profile file digests and restores the prior remembered worker install location. The workload option uses fixed loopback ports 3000, 55051–55053, 55432, 56379 and 59000. Use it only when those ports are available and the local Linux Docker engine is running. After testing, both application registrations, the test containers and their volumes were confirmed removed.

## Pending verification

Clean-host interactive installation and upgrade, adding or declining missing external dependencies through vendor prompts, the controller manager’s full graphical setup and launch sequence on a new account, physical LAN pairing, and backup restoration remain pending. The installers are unsigned. Verify checksums using a trusted copy of the release manifest.
