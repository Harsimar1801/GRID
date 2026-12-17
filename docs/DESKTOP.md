# GRID desktop worker

GRID Worker manages the bundled Go agent for one local user. Launching the app shows local system usage. The app starts with participation off. Windows users may explicitly enable opening the stopped app at sign-in. A separate [web console](../README.md#web-and-desktop) manages the cluster.

## Install

**For worker owners** follow the [Windows 0.2.1 setup wizard guide](WINDOWS_WORKER.md). The build and manual certificate steps below are for developers and legacy deployments.

For Prototype 2 review, build a fresh package from the audited branch and perform the distribution checks below. The earlier Windows 0.2.0 build is development evidence. Clean-machine installation, upgrade and physical workload verification require separate tests. [Release review](PROTOTYPE_2_RELEASE_NOTES.md)

Use Windows x64 with WebView2 and a local Linux Docker engine for execution. On a trusted development PC, install Go 1.26+, Node.js with npm, a recent stable Rust toolchain with Cargo (Rust 1.89 or newer) and Windows native build tools. The usual Windows Rust toolchain uses Visual Studio C++ Build Tools and a Windows SDK. The development host used the Windows GNU toolchain and LLVM windres.

Run these commands at the repository root, with Go, Node and Rust on PATH. Do not leave GOOS set to linux when building the app.

```powershell
npm ci
npm run release:desktop
```

The release command requires Go, 7-Zip and govulncheck on PATH. Set `SEVENZIP` and `GOVULNCHECK` to explicit executable paths if needed. It extracts the bundled worker into a disposable folder, compares it with an independent Go build, records dependency versions, checks Go advisories and prints both SHA-256 digests. Recheck an existing package using `npm run verify:desktop` in the same clean build environment. A failed or unavailable check blocks distribution. The plain Tauri build command alone does not perform these checks.

Run the resulting x64 setup program under `apps/desktop/target/release/bundle/nsis`. Install only a build you trust. The local installer is unsigned. The build hook compiles the native Go worker and the React UI before Tauri packages both. Do not replace the bundled worker or copy only the desktop executable. For an unpackaged local build use `npm run desktop -- build --debug --no-bundle`, then run `apps/desktop/target/debug/grid-desktop.exe` with its sibling files in place. Neither build needs a running web development server.

The earlier Prototype 2 review used `GRID Worker_0.2.0_x64-setup.exe`. Phase 51 uses `GRID Worker_0.2.1_x64-setup.exe`. The app identifier stays `local.grid.worker` so the existing enrollment and contribution settings remain available. Runtime cache storage starts at zero for existing profiles. Workload consent begins off on each launch.

### Verified Windows build

Use the current [portable worker kit](PHYSICAL_CLUSTER_SETUP.md#build-and-transfer-the-worker-kits) for the private LAN trial commands. The NSIS hashes below record the desktop package from Phase 26. Rebuild and verify a desktop release against current source before distributing it.

The Windows x64 release installer from this workspace is `apps/desktop/target/release/bundle/nsis/GRID Worker_0.1.0_x64-setup.exe`. Its SHA-256 is `e5a1a9a33ce4314ed696b6ec5b064acbd387cc151a931be54ef04960a320ba3e`. The extracted worker SHA-256 is `0ff6137537c5cd8af043ead2ccf07107401b90474042434e296e239f1af58ea5`. This build supersedes the interim Phase 26 installer starting with `0a8d3e31`. Retire the earlier build identified in [R02](PROTOTYPE_1_AUDIT.md). A rebuild can have a different digest. All four views of the rebuilt unpackaged app passed the Windows smoke test with participation off. No worker launched automatically. Installation and upgrade remain unverified.

This host lacked MSVC. Its GNU release build needed a local linker workaround. The verified toolchain used Rust 1.100.1 for x86_64-pc-windows-gnu with its bundled GCC linker, MSYS2 clang64 before ucrt64 on PATH for windres, and an ignored `.tools/link-desktop.go` Cargo wrapper. The wrapper passes through rustc arguments and appends the following arguments for the tauri, tauri-macros and grid-desktop packages only. These paths depend on the local MSYS2 installation.

```text
-C linker=C:/msys64/clang64/bin/clang.exe
-C link-arg=-fuse-ld=lld
-L native=C:/msys64/ucrt64/lib/gcc/x86_64-w64-mingw32/16.1.0
```

To repeat that build in the existing workspace, use a new PowerShell session from the repository root. The ignored portable toolchains and wrapper are specific to this host. The standard MSVC build above does not require them and was not tested here.

```powershell
$env:RUSTUP_HOME = "$PWD\.tools\rustup"
$env:CARGO_HOME = "$PWD\.tools\cargo"
$rust = "$env:RUSTUP_HOME\toolchains\stable-x86_64-pc-windows-gnu"
$env:PATH = "$rust\bin;C:\msys64\clang64\bin;C:\msys64\ucrt64\bin;$env:CARGO_HOME\bin;$PWD\.tools\go\bin;$env:PATH"
$env:CARGO_TARGET_X86_64_PC_WINDOWS_GNU_LINKER = "$rust\lib\rustlib\x86_64-pc-windows-gnu\bin\self-contained\x86_64-w64-mingw32-gcc.exe"
$env:CARGO_PROFILE_RELEASE_OPT_LEVEL = "1"
$env:CARGO_BUILD_JOBS = "4"
go build -o .tools/link-desktop.exe .tools/link-desktop.go
$env:RUSTC_WRAPPER = "$PWD\.tools\link-desktop.exe"
npm run release:desktop
```

## Prepare and enroll

1. Follow the [local setup](../README.md#run-a-local-cluster) to create the development .env file and start Compose. Initialize the development CA once with `go run ./cmd/grid-cert init` if needed. Start the controller with `go run ./cmd/controller`. Keep the operator account and signing files private. The prototype controller listens on loopback.
2. Build the trusted image on the worker machine before issuing time-limited credentials. Use these commands in a fresh PowerShell terminal.

```powershell
$env:GOOS = "linux"
$env:CGO_ENABLED = "0"
try {
    go build -trimpath -o workloads/lines/grid-lines ./cmd/grid-lines
    if ($LASTEXITCODE) { throw "Workload build failed" }
} finally {
    Remove-Item Env:GOOS, Env:CGO_ENABLED
}
docker build --network=none -t grid-lines:v1 workloads/lines
if ($LASTEXITCODE) { throw "Image build failed" }
docker image inspect grid-lines:v1 --format '{{.Id}}'
```

3. Open GRID Worker and select **Connection**. Set the gRPC address, normally `127.0.0.1:55051`, and paste the complete trusted `sha256:` image ID. The image can also be configured after enrollment. The address must match the controller certificate. Do not enter an HTTP URL, a token or a private key.
4. Use a unique worker ID. For local development on the same Windows account, use the following in an operator terminal. Use a new folder and a new ID if the example is already in use.

```powershell
$env:GRID_WORKER_ID = "desktop-dev-01"
go run ./cmd/grid-cert issue "$env:LOCALAPPDATA\local.grid.worker\bundle"
```

   For separate accounts, provision only `ca.pem`, `worker.pem` and `worker.key` through a trusted channel to the exact folder shown under **Connection**. Restrict access to the worker account. Never copy the signing key, operator token or controller credentials. Do not use this bundle for a second agent. See [certificate setup and revocation](LOCAL_TLS.md).

5. Choose **Enroll worker** within ten minutes of approval. The app verifies registration and disconnects. The connection screen shows the enrolled ID. **Save settings** alone does not enroll. A new controller address or changed worker certificate requires enrollment again. If registration fails, check the address, approval window, certificate validity and revocation. Follow the operator revocation and replacement procedure for expired or compromised credentials.

## Participate

Each launch starts stopped. For a dataset-only session, leave the optional runtime category empty. A profile prepared during an earlier session still needs a fresh participation decision for remote runtime execution. [Runtime setup](#runtime-setup)

- Under **Contribution**, set maximum CPU slots, RAM in MiB and concurrent tasks. The supported ranges are 1–1024 slots, 64–4096 MiB and 1–1024 tasks. The current controller admits one task and one CPU slot per worker. The container memory limit excludes Docker overhead and host processes. See [execution isolation](ISOLATION.md).
- Charging-only mode requires confirmed charging, including when readings are unavailable. A zero battery threshold disables that threshold. Set the drain level at or above the hard minimum when using both. Threshold-only mode allows an unknown initial level. [Power policy](adr/0019-worker-power-policy.md) describes recovery and hysteresis.
- Choose **More options** on Windows or **Start participation** on Linux and review the controller, identity and limits before **Allow and start**. The agent probes Docker isolation before joining. A failed probe stops startup. Check the pinned image, local Linux engine, cgroup limits and bind mount access. No unsandboxed fallback is available.
- **Overview** shows local CPU and memory approximately every two seconds. Battery readings are reported during a live session when available. The window title, tray tooltip and overview identify executing remote work. **Activity** contains up to 150 filtered lifecycle, execution, container and checkpoint events for the current app session.
- **Pause** stops new polls while retaining telemetry. An outstanding claim can still arrive. Active work can finish or yield after a checkpoint. Power observations normally update within ten seconds plus sampling and network delays. **Resume** respects controller and battery restrictions.
- **Stop**, window close and **Quit GRID Worker** close the control pipe and request shutdown. Stop before changing settings. A lost connection can leave a task awaiting lease expiry. To drain first, pause and wait for active work to finish. Minimize to keep participating. The tray offers Show, Pause, Stop and Quit where supported.
- The desktop profile is separate from CLI configuration and ignores the repository .env file. To retire a worker, stop it, revoke its ID on the controller and remove its private bundle according to your local credential policy. Uninstalling the app does not revoke a credential.

## Graphical runtime setup

Follow the [runtime approval guide](RUNTIME_APPROVALS.md) with the updated desktop, sidecar and controller. Use **Runtimes → Check requests** for controller pins, independent owner decisions and approval history. **Start approved work** starts a session for the selected invocation after confirmation. The previous 0.2.1 installer does not include this flow.

## Legacy file-based runtime setup

1. Open **Runtimes** and create the displayed runtime folder under your private desktop profile. Copy in the reviewed worker registry as `profiles.json`. Use the image IDs and format in the [runtime profile guide](RUNTIME_PROFILES.md).
2. Load reviewed images into the local Linux Docker engine with your usual Docker workflow. Set the cache limit in MiB, refresh the inventory and confirm **Prepare** for the exact image. Refresh and cleanup run with participation stopped. **Clean runtime** removes the GRID-managed cache entry and handles retired profiles. It leaves other Docker images and tags alone.
3. Place the worker-owner-approved invocation and the matching reviewed ZIP in the same runtime folder. Use these exact filenames.

| Workload category | Approval file | Local project archive |
| --- | --- | --- |
| Python | `python.json` | `python.zip` |
| C and C++ | `native.json` | `native.zip` |
| Java | `java.json` | `java.zip` |
| Software builds | `build.json` | `build.zip` |
| Video processing | `video.json` | — |
| Scientific computing | `scientific.json` | — |

4. For Python dependency preparation or an owner isolation check, use the existing [worker runtime commands](RUNTIME_PROFILES.md) with `GRID_WORKER_STATE_DIR` set to the desktop profile directory, `GRID_WORKER_RUNTIME_REGISTRY` set to its `runtimes/profiles.json` and `GRID_RUNTIME_CACHE_BYTES` set to the same limit in bytes. Perform this while the desktop worker is stopped. Configure the matching approval and registry on the controller separately.
5. Open **More options** on Windows or **Start participation** on Linux, select the optional workload category and confirm. The choice covers this session only. **Revoke permission and stop** shuts down the agent. **Cancel local work** stops the current local attempt and participation. The controller can reassign work under its existing recovery policy. Use the controller console to cancel a cluster-wide job.

Activity shows the last 50 local attempts across app launches and up to 150 lifecycle events for the current launch. Overview shows live host usage and the latest workload sample when a runtime emits one. GPU information is read-only inventory because the worker supports CPU execution.

## Linux development

Use a graphical desktop with WebKitGTK 4.1, GTK development libraries, AppIndicator if using a tray, and the usual native C build tools. Install Go, Node, Rust and a local supported Docker Linux engine. Build on the target Linux host.

```bash
npm ci
npm run desktop -- build --no-bundle
./apps/desktop/target/release/grid-desktop
```

Keep the bundled `grid-worker` executable beside `grid-desktop`. Use the bundle and runtime paths displayed in the app to provision local files. Where the desktop environment has no tray support, use the window controls. The Linux Go CLI remains available for headless workers. Native Linux desktop packaging and tray operation need target-host verification.

## Verify changes

```powershell
npm run lint
npm run build:desktop
npx playwright install chromium
npm run test:desktop
npm run desktop -- build --debug --no-bundle
cargo test --manifest-path apps/desktop/Cargo.toml
powershell.exe -NoProfile -File apps/desktop/tests/windows-smoke.ps1 -Profile debug
go test ./cmd/worker -run Desktop
```

The browser tests substitute the native bridge. The Windows smoke test requires an interactive session with GRID Worker closed. It launches the actual app, checks the inactive overview, navigates all five views, checks for accidental agent startup, and closes it. The Rust build requires generated assets and the target-specific sidecar from the native build hook.

For the real agent integration test use the [disposable Compose test environment](../README.md#verification), with GRID_TEST_CLUSTER=true and GRID_TEST_DATABASE_URL set. Set `$env:GRID_TEST_IMAGE_ID = docker image inspect grid-lines:v1 --format '{{.Id}}'`, then run `go test -count=1 -timeout 120s ./cmd/controller -run TestDesktopAgent`. This uses temporary credentials and a private database schema. It exercises enrollment, verified TLS, telemetry, a real sandboxed dataset task, event filtering and shutdown by pipe closure. No live user participation or battery discharge is required.

The native package target is Windows NSIS. The Go transport and local IPC are portable. Linux desktop packaging and tray behavior still require host validation. See [ADR 0022](adr/0022-desktop-worker.md).

