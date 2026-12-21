# Standalone GRID for Windows x64

For v0.3.0, see the [Windows installation and upgrade guide](preview/v0.3.0/INSTALLATION.md) and [release verification](PROTOTYPE_3_RELEASE_REPORT.md). The earlier v0.2.5 release has its own [review](PROTOTYPE_2_5_RELEASE_REPORT.md) and [private overlay trial](TAILSCALE_PRIVATE_TRIAL.md). The tables below describe the earlier v0.2.3 local distribution.

Version 0.2.3 is a local, unsigned distribution for trusted private computers. Transfer the controller installer to the controller and the worker installer to each contributing PC. Both can be installed on the same PC. End users do not need the repository, Go, Node.js, Rust, Python, Codex or a separate database installation.

| File in `dist/windows/0.2.3/` | Contents |
| --- | --- |
| GRID Controller_0.2.3_x64-setup.exe | Windows controller manager, Go controller with migrations, certificate tool, Compose definition, static web console and local recovery guide |
| GRID Worker_0.2.3_x64-setup.exe | Tauri owner interface, embedded frontend, Go worker, Linux amd64 dataset processor and WebView2 loader |
| SHA256SUMS.txt | SHA-256 of both final installers |

Only obtain installers from a trusted source. Compare the file hash against the checksums received through a trusted channel, for example with Windows PowerShell `Get-FileHash -Algorithm SHA256 .\*.exe`. The checksums do not authenticate the publisher. Windows may warn about an unknown publisher. Do not disable protection or bypass organizational controls.

## Prerequisites

- Use a private account on a supported x64 Windows PC. Windows 11 is recommended. Controller requires .NET Framework 4.8 and a modern browser. Worker requires Microsoft Edge WebView2 Runtime. Its installer can invoke the interactive Microsoft bootstrapper if the runtime is missing.
- Use [Docker Desktop](https://docs.docker.com/desktop/setup/install/windows-install/) with a local Linux engine, hardware virtualization and Compose v2. Use the Docker Desktop WSL 2 setup or supported equivalent. Review vendor requirements, terms, restart and elevation prompts yourself. The controller needs Docker for data services. Workers need Docker for workload execution. Neither installer provisions Docker or WSL.
- Allow space and connectivity for initial image preparation. Infrastructure uses PostgreSQL 17 Alpine, Redis 7.4.7 Alpine and SeaweedFS 3.97. The controller explicitly asks before downloading missing service images. The dataset processor can be built from the bundled binary on approval. Optional Prototype 2 runtime images require independent provisioning and approval. See [runtime approvals](RUNTIME_APPROVALS.md). No runtime registry credentials or private profile is bundled.

## First launch

1. Install **GRID Controller** and open it from Start. Start Docker Desktop. Use **Check services**. A stopped Linux engine, missing Compose, or remote Docker context must be resolved before preparation.
2. Leave **This computer only** selected for one PC. For other PCs choose the actual private Wi-Fi or Ethernet IPv4 address before **Create profile and TLS**. Reserve this address. GRID creates the database and object-store secrets, CA, server certificate and operator token. It never changes firewall rules. If the profile already exists, reconnect the original network and refresh interfaces. Address changes and certificate rotation require administrator planning.
3. Click **Prepare services**, review the download prompt and wait. Then **Start controller**. Only this action starts the services and runs migrations. Allow several minutes for storage and database startup. Use **Check services** again. Expect running postgres, redis and objects, ready controller API, database and dashboard, and a successful object store check.
4. **Open dashboard** at [127.0.0.1:3000](http://127.0.0.1:3000/). Use **Show token** and enter the private token in Settings on the controller PC. The display clears after 30 seconds. Keep the operator credential off worker devices and out of messages and screenshots.
5. Install and open **GRID Worker** on the other PC. Review detected hardware and prerequisite diagnostics. Click **Prepare bundled runtime** if you approve local Docker preparation. Wait for the image ID before asking for a code.
6. In GRID Controller enter a new worker ID such as laptop-2 and click **Invite worker**. Send only the displayed IPv4 address with port 55051 and one-use code privately to that owner. Invitations expire after five minutes. Use **Cancel invitation** for an outstanding code and **Revoke worker** by ID for an issued credential. Revocation does not undo prior work.
7. In the [worker wizard](WINDOWS_WORKER.md), discover the controller or enter the address manually. Check it with the operator, click **Test connection**, enter the code and click **Pair and enroll**. Check registration in Dashboard → Workers. After enrollment, review CPU, RAM, concurrency and battery limits. **Finish with sharing off** leaves the worker disconnected. **Allow datasets & start** begins participation. A separate decision is required for each general-purpose workload configuration. Stop from the window or tray.

Permit only trusted worker IPs on controller TCP 55051 and temporary TCP 55053 during pairing. Optional discovery needs UDP 55054 on the worker. Hotspots may isolate peers. Use manual entry if broadcast fails. Never forward ports publicly. Keep API 55052, dashboard 3000, PostgreSQL 55432, Redis 56379 and storage 59000 local. If startup fails, stop duplicate launchers, check Docker health, disk, profile completeness and port conflicts. Never delete volumes to resolve a conflict.

## Shutdown, upgrade and recovery

Finish active jobs and stop workers. Click **Stop services** and check that the containers stopped. Close both applications before updating them in the same Windows account. Do not run the developer launcher concurrently. If the manager was interrupted, check Docker Desktop before relying on a stopped state. The manager reuses the default GRID-LAN controller profile and the existing Compose project name calculated from its absolute path. Nonstandard profiles require their original deployment workflow.

**Before upgrading**, follow the [offline backup and restore guide](../apps/controller/Guide.txt), also installed under **Backup and recovery guide**. Keep the entire private profile, both PostgreSQL and object volumes and the matching release together. Rehearse restoration on an isolated clean host before relying on the backup. A restore can roll back credential revocations. Do not launch an older binary against a migrated database.

Remove packages from Windows Settings → Apps. The controller uninstaller targets application files only. It retains `%LOCALAPPDATA%\GRID-LAN\controller` and Docker data. Revoke retired workers at the controller, stop participation, disable optional sign-in launch, exit the tray app and select removal of application data on full uninstall if retiring the identity. Remove unwanted Docker images separately after checking for other users. Uninstallation does not uninstall shared prerequisites.

## Phase 51 audit and verification limits

Phase 51 already had a graphical, current-user worker bundle, hardware and Docker diagnostics, secure discovery and manual pairing, opt-in local runtime preparation, resource controls, tray, and uninstall hook. The earlier controller workflow required development tools, a checkout and separate dashboard hosting. This release packages those components and uses the existing trust and enrollment mechanisms. The design is recorded in [ADR 0047](adr/0047-standalone-windows.md).

The [installation verification report](INSTALLATION_VERIFICATION_REPORT.md) records the actual NSIS install and uninstall, disposable Compose startup, TLS pairing and reference workload results from one Windows PC. Clean-host installation, pairing across physical machines and restoration from exported volumes remain pending.

## Maintainers

After packaging, run `python scripts/distribution/smoke.py` with port 3000 free. This checks both installer hashes, extracts the controller, generates temporary certificates and verifies that a missing database prevents readiness. For a disposable integration run use `python scripts/distribution/smoke.py --postgres-bin "C:\Program Files\PostgreSQL\18\bin"` with loopback ports 3000 and 55051–55053 free. It starts a temporary local database, checks dashboard delivery and storage failure reporting, pairs the extracted worker without enabling participation, restarts the controller and revokes the test credential. Both checks leave installed profiles alone. PostgreSQL binaries are a test prerequisite only.

From the root on a Windows x64 build machine, use the development toolchains in the README, Windows Framework64 C# compiler, Python 3, 7-Zip and NSIS 3.13. Run `npm ci` then `python scripts/distribution/windows.py`. Set SEVENZIP or MAKENSIS to absolute paths if needed. The builder uses the desktop version, runs profile tests, extracts both installers, compares the payloads byte-for-byte and writes checksums. Use --reuse-builds only for packaging retries with matching current Go, web and Tauri build outputs. Keep generated files out of Git.
