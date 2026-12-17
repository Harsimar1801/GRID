# Running trusted dataset workloads

The shared [container policy](PROTOTYPE_2_SECURITY.md#container-policy) requires Docker's built-in seccomp profile, rejects declared image volumes and limits writable temporary storage. The runtime verification command is separate from dataset participation.

The worker requires both explicit participation and a local image pin before it claims tasks. Leaving `GRID_EXECUTION_IMAGE_ID` empty enables the previous membership and telemetry behavior for participating workers. A disabled worker exits before contacting Docker or GRID.

## Build and opt in

Follow [local enrollment](LOCAL_TLS.md) to provision the controller and worker. The controller needs the existing S3 settings. Use the local Linux Docker engine with cgroup v2, seccomp, CPU quotas, memory and swap accounting and PID limits. Windows workers use Docker Desktop in Linux container mode. The build assumes the Docker engine and the local Go toolchain target the same CPU architecture.

From the repository root in the worker terminal, build the reviewed source and pin the resulting local image. Build before issuing a fresh enrollment if compilation could exceed the ten-minute enrollment window. Keep the image ID with the worker's local settings. A rebuild may change the ID. Recheck the source before updating a pin.

### Windows PowerShell

```powershell
$env:GOOS = "linux"
$env:CGO_ENABLED = "0"
go build -trimpath -o workloads/lines/grid-lines ./cmd/grid-lines
$buildStatus = $LASTEXITCODE
Remove-Item Env:GOOS, Env:CGO_ENABLED
if ($buildStatus) { throw "GRID workload build failed" }
docker build --network=none -t grid-lines:v1 workloads/lines
if ($LASTEXITCODE) { throw "GRID image build failed" }
$env:GRID_EXECUTION_IMAGE_ID = docker image inspect grid-lines:v1 --format '{{.Id}}'
if ($LASTEXITCODE) { throw "GRID image inspect failed" }
$env:GRID_PARTICIPATE = "true"
$env:GRID_TLS_DIR = ".grid/worker"
go run ./cmd/worker
```

### Linux

```sh
GOOS=linux CGO_ENABLED=0 go build -trimpath -o workloads/lines/grid-lines ./cmd/grid-lines &&
docker build --network=none -t grid-lines:v1 workloads/lines &&
GRID_EXECUTION_IMAGE_ID=$(docker image inspect grid-lines:v1 --format '{{.Id}}') &&
export GRID_EXECUTION_IMAGE_ID &&
GRID_PARTICIPATE=true GRID_TLS_DIR=.grid/worker go run ./cmd/worker
```

Start the controller with `go run ./cmd/controller` in its own terminal. In the operator terminal, `go run ./cmd/grid demo` writes two dataset objects and submits a job. With a ready worker the expected result is `succeeded 2/2 partitions, 5 lines`. The first pair of isolation and completion log entries is the startup probe. Later entries describe actual tasks.

## Local settings and behavior

| Setting | Worker behavior |
| --- | --- |
| GRID_EXECUTION_IMAGE_ID | Full local sha256 ID for the reviewed grid-lines:v1 image. Startup checks the tag against the pin. Every container uses the ID with pulling disabled |
| GRID_EXECUTION_TIMEOUT | Default 45s, accepts 1s through 1h. The worker uses the smaller of this duration and the advertised lease minus one second, measured from the start of the claim |
| GRID_CPU_SLOTS | The current controller admits one CPU slot. Docker enforces one CPU-equivalent of time even when the configured ceiling is higher |
| GRID_MEMORY_MIB | Container memory cap of 64 to 4096 MiB. Swap allowance is zero. The worker separately uses the setting as a Go memory target |
| GRID_MAX_CONCURRENT_TASKS | The worker processes one task at a time, including staging and cleanup. All valid local ceilings are at least one |

The legacy `dataset.lines.v1` operation counts LF delimiters and a final nonempty unterminated line in an immutable `datasets/` object up to 256 MiB. The rebuilt image also executes the typed managed CSV, JSON Lines, text and image adapters with the same entrypoint and sandbox policy. Uploading data cannot install an executable or select a runtime. See the [managed workload API](WORKLOADS.md).

The worker holds an exclusive OS lock on its profile during execution. It stages partition and task files in a private execution directory under the worker state directory. The default location is the user configuration directory under `grid`, and desktop uses its app profile. On restart it reconciles containers with its matching `grid.owner` label and removes abandoned task directories and partition files under the locked root. Keep the profile private and protect it with an owner-only ACL on Windows. Allow up to 256 MiB free temporary disk per execution slot. The container sees read-only input and, for managed workloads, a read-only operation descriptor. Its private 1 MiB output tmpfs disappears when the container stops. GRID captures a bounded result and a small set of diagnostic events. The queue persists the result after lease validation.

Use task or job cancellation from the [controller API](CONTROLLER_API.md), or stop the worker with Ctrl+C. The worker checks ownership every second while running. Controller latency, the five-second RPC timeout and Docker cleanup affect stop latency. Shutdown and transport loss can leave a lease outstanding until normal expiry. Timeout failures use queue retry policy when the worker can still report.

## Troubleshooting

- If the runtime probe fails, check `docker info`, Docker CLI availability, daemon permissions and Linux engine selection. The worker deliberately uses the local default Docker socket or Windows named pipe. Remote contexts and custom socket locations are unsupported.
- For a pin mismatch, inspect the local image and rebuild from the reviewed source. An empty pin opts out of execution.
- For isolation failures, check cgroup v2, swap and CPU limits, seccomp and PID support. Ensure Docker can bind a file from the worker's private execution directory. Avoid commas or quotes in that directory path.
- If cleanup fails, the worker stops taking tasks. Inspect `docker ps -a --filter label=grid.operation` and the worker's temporary files. Confirm ownership and inactivity before removing any orphaned resources.

## Verification

With the build above and the [test environment](../README.md#verification), set `$env:GRID_TEST_IMAGE_ID = $env:GRID_EXECUTION_IMAGE_ID` in PowerShell or `export GRID_TEST_IMAGE_ID="$GRID_EXECUTION_IMAGE_ID"` on Linux. Run `go test -count=1 -timeout 120s ./...`. The real Docker and compiled-worker tests require the opt-in test pin. Run the suite from the host. Keep the Docker socket outside containers.

See [ADR 0010](adr/0010-worker-isolation.md) for the trust assumptions and remaining limits.
