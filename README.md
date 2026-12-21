# GRID

**Elastic Distributed Computing Engine with Adaptive Resource Scheduling and Fault-Tolerant Execution Recovery**

GRID pools CPU time from consenting personal computers. Prototype 1 runs predefined CSV, JSON Lines, text and image operations in isolated worker containers. PostgreSQL commits one result per partition and retries abandoned work. See the [workload API](docs/WORKLOADS.md).

Prototype 2 adds opt-in private execution for reviewed Python, C/C++, Java, offline builds, FFmpeg and numerical workloads. The controller and each participating owner approve matching invocations and pinned images. General-purpose participation starts disabled. The current review covers local execution. Physical multi-computer verification remains pending for both prototypes. [Release review](docs/PROTOTYPE_2_RELEASE_NOTES.md) · [Security audit](docs/PROTOTYPE_2_SECURITY_AUDIT.md)

Prototype 3 adds bounded task graphs for approved media processing, native compilation, Blender frame rendering, scientific computations and explicit Python, Java and C/C++ project plans. The `v0.3.0-dev` milestone tracks the verified Prototype 3 source. Public installer packaging and release publication are deferred until Prototype 4 is complete. Physical multi-computer testing remains pending. [Release notes](docs/preview/v0.3.0/RELEASE_NOTES.md) · [Installation](docs/preview/v0.3.0/INSTALLATION.md) · [Distributed workload guide](docs/PARALLEL_WORKLOADS.md) · [Security audit](docs/PROTOTYPE_3_SECURITY_AUDIT.md)

| Goal | Start here |
| --- | --- |
| Install without a development checkout | [Windows x64 controller and worker installers](docs/WINDOWS_DISTRIBUTION.md) |
| Run a local dataset job and a Prototype 2 runtime job | [Reproducible demonstration](docs/PROTOTYPE_2_DEMO.md) |
| Prepare an image, request permission and start approved work | [Graphical approval guide](docs/RUNTIME_APPROVALS.md) |
| Try a different reviewed runtime | [Example workloads](examples/README.md) · [Runtime setup](docs/RUNTIME_PROFILES.md) |
| Install workers and run a private LAN trial | [Physical cluster setup](docs/PHYSICAL_CLUSTER_SETUP.md) · [Prototype 1 trial guide](docs/DEMO_GUIDE.md) |
| Use the command line or diagnose a failure | [CLI](docs/CLI.md) · [Troubleshooting](docs/PROTOTYPE_2_TROUBLESHOOTING.md) |
| Review design and results | [Architecture](docs/ARCHITECTURE.md) · [Benchmark evidence](docs/BENCHMARK_RESULTS.md) · [Project state](docs/PROJECT_STATE.md) |

Agents must follow [AGENTS.md](AGENTS.md). See the [Prototype 3 roadmap](docs/PROTOTYPE_3_ROADMAP.md) and [verified implementation state](docs/PROTOTYPE_3_STATE.md).

## Private Wi-Fi setup on Windows

For a controller laptop and two worker laptops, follow the complete [physical cluster setup](docs/PHYSICAL_CLUSTER_SETUP.md). Physical multi-computer testing remains pending verification. Use a private network and obtain each worker owner's consent.

1. Install Go 1.26 or newer, Python 3.12 or newer, Docker Desktop with Linux containers, Docker Compose v2, and Node.js with npm on the controller. Install Python 3.12 or newer and Docker Desktop with Linux containers on each worker. Verify that Docker is running.
2. On the controller, find its private Wi-Fi IPv4 address with `ipconfig`. Replace the example IP below. Run from the repository root and keep the controller terminal open.

   ```powershell
   $base = Join-Path $env:LOCALAPPDATA "GRID-LAN"
   New-Item -ItemType Directory -Force $base | Out-Null
   icacls.exe $base
   $controller = Join-Path $base "controller"
   $rpc = "192.168.50.10:55051"
   python scripts/demo/controller.py --profile $controller start --rpc $rpc
   ```

   Check that the directory is private to your account. The controller creates its own CA and server certificate. Reuse this profile and IP when restarting.
3. In a second controller terminal, create a worker kit in a new directory and issue a separate enrollment bundle for each machine shortly before installation. Each worker must first register within ten minutes.

   ```powershell
   $base = Join-Path $env:LOCALAPPDATA "GRID-LAN"
   $controller = Join-Path $base "controller"
   python scripts/demo/package_worker.py "$base/kits"
   python scripts/demo/controller.py --profile $controller issue local-1 "$base/local-1-enrollment"
   python scripts/demo/controller.py --profile $controller issue laptop-2 "$base/laptop-2-enrollment"
   python scripts/demo/controller.py --profile $controller issue laptop-3 "$base/laptop-3-enrollment"
   ```

   Transfer `grid-worker-windows-amd64.zip`, its `package_sha256` from `checksums.json`, `scripts/demo/worker.py`, `scripts/diagnostics/check.py`, and `scripts/grid_lan.py` to each remote laptop. Keep the scripts' relative paths. Privately transfer only the matching enrollment folder to each worker. Keep the CA signing key, controller key and operator token on the controller.
4. On each laptop, put its ZIP and enrollment folder in `%LOCALAPPDATA%\GRID-LAN`. In PowerShell, from the folder containing `scripts`, set the unique ID, controller IP and verified kit hash. For the controller laptop use `local-1` and point the ZIP argument at `$base/kits/grid-worker-windows-amd64.zip`.

   ```powershell
   $base = Join-Path $env:LOCALAPPDATA "GRID-LAN"
   $id = "laptop-2"
   $worker = Join-Path $base $id
   $rpc = "192.168.50.10:55051"
   $sha = "REPLACE_WITH_TRUSTED_WINDOWS_KIT_SHA256"
   python scripts/demo/worker.py --profile $worker install "$base/grid-worker-windows-amd64.zip" --sha256 $sha --bundle "$base/$id-enrollment" --rpc $rpc --worker-id $id --memory 128
   python scripts/diagnostics/check.py tls --rpc $rpc --bundle "$worker/enrollment"
   python scripts/demo/worker.py --profile $worker start --participate
   ```

   Use `laptop-3` for the third machine. Each launch requires `--participate`. The example permits one CPU-equivalent, one task and 128 MiB per worker.
5. From another controller terminal, run `npm ci` once and `npm run dev`. Open [http://127.0.0.1:3000](http://127.0.0.1:3000), enter the token in `%LOCALAPPDATA%\GRID-LAN\controller\certs\operator.token` under Settings, and use Create Workload to upload and process a supported dataset. The [demo guide](docs/DEMO_GUIDE.md) explains reproducible test datasets and result checks.

If a worker cannot connect, check the IP, Wi-Fi client isolation and the controller firewall. With the administrator's approval, allow inbound TCP 55051 on the private interface from the worker IPs. The API and storage ports remain local. Run `python scripts/diagnostics/check.py cluster --token-file "$controller/certs/operator.token"` on the controller to check registrations and health. The setup guide covers TLS errors, revocation, stopping, uninstalling, and safe cleanup.

## Run a local cluster

Use Go 1.26 or later and Docker Compose v2 or later with Linux containers. The UI and protocol generation also use Node.js and npm. Run commands from the repository root. Use separate terminals for the controller, worker and CLI. For a PowerShell session in this workspace with the portable Go installation, run this in each terminal if Go is missing from PATH.

```powershell
$env:Path = "$PWD\.tools\go\bin;$PWD\.tools;$env:Path"
```

1. Copy `.env.example` to `.env` on first use. Use `Copy-Item .env.example .env` in PowerShell or `cp .env.example .env` on Linux. Shell environment variables take precedence. The sample infrastructure is for isolated local development.

2. Start the services. On first setup initialize the local CA, then issue a worker bundle. The provisioning command uses the configured worker ID or the local profile UUID. Start the worker within ten minutes of issuance. On subsequent launches reuse those files and skip both grid-cert commands. See [local certificate setup and revocation](docs/LOCAL_TLS.md).

```sh
docker compose up -d --wait --wait-timeout 310
go run ./cmd/grid-cert init
go run ./cmd/grid-cert issue .grid/worker
go run ./cmd/controller
```

3. Explicitly opt in a worker. For dataset execution, follow the [trusted image build and launch instructions](docs/ISOLATION.md) in the worker terminal. For membership and telemetry only, use the commands below with an empty image pin. By default the worker creates and reuses a UUID in the current user's GRID configuration directory. Keep database credentials on the controller host.

```powershell
$env:GRID_PARTICIPATE = "true"
$env:GRID_TLS_DIR = ".grid/worker"
go run ./cmd/worker
```

On Linux use `GRID_TLS_DIR=.grid/worker GRID_PARTICIPATE=true go run ./cmd/worker`.

4. Use `GET /v1/workers` with the operator token to verify registration, heartbeat and telemetry timestamps. With an execution-enabled worker, run `go run ./cmd/grid demo` in the operator terminal to process two partitions and verify the five-line total.

PostgreSQL has four minutes of startup grace for slow recovery of persisted volumes. If readiness fails, check `docker compose ps` and `docker compose logs --tail 60 postgres` for recovery progress, disk errors or authentication failures. Keep the volumes intact. Retry readiness once recovery completes. The isolated `pwsh -File scripts/test-slow-start.ps1` check exercises a delayed start with temporary storage.

Stop workers and controller with Ctrl+C. An interrupted lease is recoverable after expiry. Use `docker compose down` to stop infrastructure while retaining named volumes. Demo objects and job history persist.

## Local services and settings

| Component | Loopback port | Configuration |
| --- | --- | --- |
| PostgreSQL | 55432 | `POSTGRES_PASSWORD` and matching `GRID_DATABASE_URL` for controller |
| Redis | 56379 | `GRID_REDIS_ADDR` for controller notifications. Set empty to disable |
| SeaweedFS S3 | 59000 | `GRID_OBJECT_ADDR`, `GRID_OBJECT_ACCESS`, `GRID_OBJECT_SECRET`, `GRID_OBJECT_BUCKET`, `GRID_OBJECT_TLS` for dataset fixtures and the demo |
| Controller gRPC | 55051 | `GRID_RPC_ADDR` and `GRID_TLS_DIR`. Workers use mutual TLS. Operators use verified TLS with an operator token |
| Controller HTTP | 55052 | `GRID_HTTP_ADDR` for REST, probes and the read-only console feed. The console uses the default address |
| Next.js | 3000 | `http://127.0.0.1:3000` |

Use simple alphanumeric or hyphenated Compose credentials because the local S3 config is generated as JSON. Changing the PostgreSQL password in Compose does not rotate an initialized database. Controller leases use `GRID_LEASE_SECONDS` from 5 to 3,600. Use `GRID_LOG_LEVEL` for structured stderr logs.

### Worker configuration

The worker reads environment variables and the local `.env` at startup. Environment variables take precedence. Restart to apply changes.

| Setting | Behavior |
| --- | --- |
| `GRID_PARTICIPATE` | Defaults to disabled. Set `true` to connect and register |
| `GRID_RPC_ADDR`, `GRID_TLS_DIR` | Controller host and port, plus the worker directory containing ca.pem, worker.pem and worker.key |
| `GRID_WORKER_STATE_DIR` | Optional profile directory. Defaults to `grid` under the OS user configuration directory, typically `%APPDATA%` on Windows and `$XDG_CONFIG_HOME` or `~/.config` on Linux |
| `GRID_WORKER_ID` | Optional stable override for existing IDs. Leave empty to generate and persist a UUID in `worker-id`. Use a separate profile directory for each additional agent |
| `GRID_CPU_SLOTS`, `GRID_MEMORY_MIB` | CPU ceiling of 1–1,024 Go execution slots and soft Go memory target of 64–4,096 MiB. The current controller protocol accepts a one-slot registration |
| `GRID_MAX_CONCURRENT_TASKS` | Local ceiling of 1–1,024, default 1. The current worker runs one task at a time |
| `GRID_EXECUTION_IMAGE_ID` | Optional full local ID of the reviewed grid-lines:v1 image. Requires explicit participation and a verified Linux Docker runtime |
| `GRID_EXECUTION_TIMEOUT` | 1s to 1h, default 45s. The earlier lease deadline also bounds execution |
| `GRID_TELEMETRY_INTERVAL` | Time between hardware reports after registration. Defaults to 1m and accepts 15s through 1h |

Use a local filesystem that supports hard links for the identity directory. A legacy `.env` that sets `GRID_WORKER_ID=local-1` still uses that override. The agent retries connections and registration with capped exponential backoff and jitter. It attempts to unregister its latest session within two seconds when stopped. An unexpected exit or offline shutdown can leave the session registered until the next connection.

### Worker power policy

Power controls apply to opted-in workers. Configure them in the worker environment.

| Setting | Default | Effect |
| --- | --- | --- |
| `GRID_CHARGING_ONLY` | `false` | Execute only when charging is confirmed. Unknown charging is treated as restricted. |
| `GRID_BATTERY_DRAIN_PERCENT` | `0` | At or below this level, stop accepting tasks and hand off checkpoint-capable work at a batch boundary. Zero disables the threshold. |
| `GRID_MIN_BATTERY_PERCENT` | `0` | At or below this level, cancel in-progress execution and use the existing retry budget. Zero disables the threshold. |
| `GRID_WORKER_PAUSED` | `false` | Start with execution paused while remaining registered for telemetry. |
| `GRID_WORKER_PAUSE_FILE` | empty | Create the configured local file to request graceful pause while the worker is running. Remove it to resume subject to power and controller policies. |

Use a drain threshold greater than or equal to the minimum when both are set. With threshold-only policy, an initially unavailable battery level permits participation. A low reading stays restrictive across temporarily missing samples. See the migration and handoff semantics. [ADR 0019](docs/adr/0019-worker-power-policy.md)

## Controller operations

The [GRID CLI](docs/CLI.md) supports saved profiles, authenticated cluster and workload commands, live log replay and verified artifact downloads. Build it with `go build ./cmd/grid`.

The controller defaults to estimated completion time scheduling. Configure the strategy, fairness window and resource weights using the [scheduler guide](docs/SCHEDULING.md).

Use `GET /healthz` for process liveness and `GET /readyz` for current PostgreSQL readiness. Both are available without credentials on the local HTTP listener. Operator routes under `/v1/` require the shared bearer token. See the [API reference](docs/CONTROLLER_API.md) for job submission, inspection, task details, cancellation and the cluster registry.

By default the controller listeners use distinct loopback addresses. The private LAN profile allows the worker listener to bind a specific private address with mutual TLS. `GRID_SHUTDOWN_TIMEOUT` defaults to 12s and accepts 1s through 1m. SIGINT or SIGTERM stops new work and drains requests before releasing PostgreSQL. On restart, the same schema preserves the cluster identity, registrations, job history, task attempts, outstanding leases and checkpoints.

Migration 004 retires legacy registration sessions. Issue a client certificate for each existing worker ID. Reconnecting with the approved certificate rotates the session. Clean worker shutdown records departure when the controller is reachable. See [worker health](docs/adr/0014-worker-health.md) for heartbeat settings, failure detection, drain controls and recovery.

Managed CSV, JSON Lines and text jobs save progress every 500 records by default. Set `checkpoint_records` on [job submission](docs/WORKLOADS.md) to tune or disable it. Update controllers and workers before submitting batched jobs. See [migration 012, recovery points and measured costs](docs/adr/0016-batch-checkpoints.md).

Use the authenticated [job ETA API](docs/CONTROLLER_API.md#job-eta) for current remaining time, confidence and recent history. Estimates update from PostgreSQL every two seconds and on request. Treat low-confidence ranges as provisional.

Elastic balancing is enabled by default. Opted-in workers can take pending work during a job. Review [thresholds and cooldowns](docs/SCHEDULING.md#elastic-balancing) and [migration 014](docs/adr/0018-elastic-balancing.md) when upgrading.

## Web and desktop

```sh
npm ci
npm run dev
```

Open [the local console](http://127.0.0.1:3000). Use Settings to enter the operator token from `.grid/operator.token`. Operator views read live cluster data, and managed submissions require configured object storage. A compatible opted-in worker with the pinned image executes submitted work. See [console data and measurements](docs/adr/0021-computing-console.md). `npm run build` exports static assets to `apps/web/out`. 

[Install GRID Controller and GRID Worker for Windows without a terminal](docs/WINDOWS_DISTRIBUTION.md). The 0.2.3 private test installers include the dashboard, controller, certificate issuer, worker agent and dataset processor. Workers still need WebView2 and a compatible local Linux Docker engine. Participation starts off.

[GRID Worker for Windows](docs/DESKTOP.md) is a separate Tauri and React application. It manages the bundled Go worker through private pipes. Use `npm run release:desktop` for the installer and mandatory payload checks described in the desktop guide. Enrollment is separate from granting permission to run tasks. Each launch starts with participation off.

## Verification

See the [Prototype 1 security and reliability audit](docs/SECURITY_AUDIT.md) for the tested trust boundaries, required local protections and residual risks.

The [benchmark suite](docs/BENCHMARKS.md) runs seven deterministic workloads with one to four local agents, mixed simulated capabilities and six fault scenarios. It exports reusable inputs and references, checks every downloaded artifact and writes JSON and Markdown reports. See [manual multi-device trials](docs/BENCHMARKS.md#manual-multi-device-validation) for physical cluster measurements.

See the [controller API](docs/CONTROLLER_API.md) for queue policy fields and [optional submission keys](docs/CONTROLLER_API.md#submission-keys). GRID permits repeated execution and accepts at most one successful result per task.

Before migration 016, drain active work and stop old controllers. Upgrade controllers and workers together. Old agents cannot claim. A new registration fences writes from the old session. Unfinished pre-upgrade leases must expire or be cancelled. See [execution consistency and upgrade guidance](docs/adr/0020-execution-consistency.md).

On worker loss, GRID preserves live leases and committed partitions. Unfinished tasks return to the durable retry queue after expiry and wait for a compatible healthy worker. Inspect `GET /v1/jobs/{id}/recovery` with the operator token for [recovery history](docs/CONTROLLER_API.md#recovery-history). Review [failure classifications, checkpoint validation and migration 011](docs/adr/0015-distributed-recovery.md) before upgrading.

The authenticated [dataset API](docs/DATASETS.md) supports multipart ingestion, metadata, verified downloads and deletion. The storage integration test uses the configured S3 bucket and an isolated database schema.

```sh
gofmt -l cmd internal
go mod verify
go vet ./...
go test -count=1 ./...
docker compose config -q
npm run lint
npm run build
npx playwright install chromium
npm run test:web
```

The browser suite includes a real controller test. Use the Docker fixtures and set `GRID_TEST_WEB=true` and `GRID_TEST_IMAGE_ID`, with ports 3000 and 55052 free. Run `go test -count=1 -v ./cmd/controller -run '^TestConsoleBrowser$'`. The browser uses the static export built by the previous command.

Database tests skip without a test URL. The full cluster test starts two temporary test clients, uses isolated PostgreSQL schemas, and writes two tiny objects to the configured bucket per run. Use the disposable Compose stack. In PowerShell with sample credentials run the following.

```powershell
$env:GRID_TEST_DATABASE_URL = "postgres://grid:grid-local-dev@127.0.0.1:55432/grid?sslmode=disable"
$env:GRID_TEST_CLUSTER = "true"
go test -count=1 -v ./...
$env:GRID_REDIS_ADDR = ""
go test -count=1 -run TestCluster -v ./internal/postgres
```

On Linux export the same variables with `export NAME=value`. Run `go test -race -count=1 ./...` with a supported C toolchain. Use a fresh shell afterward to restore normal environment defaults. See [verification notes](docs/PROJECT_STATE.md) for tested platforms.

## Protocol changes

The generated Go bindings are tracked. Install these generators on PATH and run Buf from the root npm workspace after editing the proto.

```sh
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.11
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.1
npm run generate
npm run lint
```
