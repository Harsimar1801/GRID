# Approved offline software builds

Builds default to one attempt. A successful build checkpoint can be promoted after worker loss. An interrupted build needs [explicit retry authorization](RUNTIME_RECOVERY.md) to start again.

[Runtime scheduling](RUNTIME_SCHEDULING.md) requires matching `GRID_CONTROLLER_RUNTIME_REGISTRY` and `GRID_WORKER_RUNTIME_REGISTRY` pins, fresh hardware and runtime reports, and a prepared local profile. The single-worker examples below can optionally use an approved group with `additional_workers`.

`grid.build.v1` builds **one reviewed project** on one consenting private worker. It is disabled by default. Keep controller and worker on matching versions. See [ADR 0034](adr/0034-offline-builds.md) and [the isolation model](PROTOTYPE_2_SECURITY.md).

## Pick a profile

Start with a sample. Keep its root descriptor unchanged, including tool configuration. Update `grid.json` to list the exact source paths when adding or removing files. V1 accepts 1–64 declared sources, empty `dependencies` and `inputs`, no entry point or JARs, and no other files. Descriptors are compared after normalizing CRLF and trimming surrounding whitespace. The ZIP hash covers the actual bytes. Packaging and worker staging both validate the archive before the container extracts it.

| Profile and sample | Descriptor and source layout | Fixed offline target | Download |
| --- | --- | --- | --- |
| [cmake](../examples/build/cmake) | CMakeLists.txt and C/C++ sources and headers directly under src | Release static library, one build thread | libgrid.a |
| [maven](../examples/build/maven) | pom.xml and src/main/java/**/*.java | Maven compiler 3.10.1 and JAR 3.3.0 from the image repository | grid.jar |
| [gradle](../examples/build/gradle) | build.gradle and src/main/java/**/*.java | Gradle 4.4.1 Java JAR, one worker, no daemon | grid.jar |
| [go](../examples/build/go) | go.mod and root Go library sources | Archive with cgo, automatic toolchain download and module proxy disabled | grid.a |
| [node](../examples/build/node) | package.json, build.js and optional src/**/*.js | Node runs build.js directly inside the sandbox and collects /output/grid.js | grid.js |

The image supplies all tools and libraries. No third-party project dependencies, online downloads, custom flags, extra Gradle plugins, wrapper scripts or arbitrary build commands are accepted. The Node project is executable code. Review all source before approving. Treat downloaded artifacts and logs as untrusted.

## Prepare privately

Use [existing enrollment and private mTLS](PHYSICAL_CLUSTER_SETUP.md) with a source-built Prototype 2 controller and worker. The participating worker needs its ordinary reviewed dataset executor and explicit resource limits. Use a private directory outside the checkout. These PowerShell commands run at the repository root. Only the administrator builds the development image. Its base and Debian packages can change, so inspect and approve the resulting immutable local ID. Reuse that exact image for repeat measurements.

```powershell
$kind = "node"
$private = Join-Path $HOME "grid-offline-build"
New-Item -ItemType Directory -Path $private -ErrorAction Stop | Out-Null
docker build -t grid-build:dev workloads/build
if ($LASTEXITCODE) { throw "Image build failed" }
$image = docker image inspect grid-build:dev --format '{{.Id}}'
if ($image -notmatch '^sha256:[0-9a-f]{64}$') { throw "Missing image" }
$registry = Join-Path $private "registry.json"
@{version=1; profiles=@(@{kind=$kind; image_id=$image})} | ConvertTo-Json -Depth 4 | Set-Content -Encoding ascii $registry
$env:GRID_WORKER_RUNTIME_REGISTRY = $registry
$env:GRID_RUNTIME_CACHE_BYTES = "4294967296"
$cap = go run ./cmd/worker runtime prepare $kind --approve $image | ConvertFrom-Json
if ($cap.status -ne 'ready') { throw "Review runtime status" }
$zip = Join-Path $private "project.zip"
$digest = go run ./cmd/grid-project pack "./examples/build/$kind" $zip
if ($digest -notmatch '^[0-9a-f]{64}$') { throw "Packaging failed" }
if (!$env:GRID_WORKER_ID) { throw "Set the enrolled worker ID first" }
$approval = Join-Path $private "approval.json"
@{worker=$env:GRID_WORKER_ID; package_sha256=$digest; profile=$kind; image_id=$image; tool_version=$cap.version; cpu_percent=100; ram_mib=512; timeout_seconds=60} | ConvertTo-Json | Set-Content -Encoding ascii $approval
```

Both administrators must review the ZIP and compare its SHA-256 independently. Install the same reviewed registry and approval JSON at private local paths on each machine. Keep credentials local. The worker must retain the exact ZIP. An uploaded package alone cannot authorize a build. A single worker advertises one project approval per process.

On the configured **controller**, set the paths and start the updated controller. Apply migration 025 through normal startup.

```powershell
$env:GRID_CONTROLLER_RUNTIME_REGISTRY = Join-Path $HOME "grid-offline-build/registry.json"
$env:GRID_CONTROLLER_BUILD_APPROVAL = Join-Path $HOME "grid-offline-build/approval.json"
$env:GRID_LEASE_SECONDS = "120"
go run ./cmd/controller
```

On the **worker**, use the same state directory, registry and cache budget used for preparation. Keep the existing `GRID_EXECUTION_IMAGE_ID` set to the dataset image. Set participation only after owner consent.

```powershell
$env:GRID_WORKER_BUILD_APPROVAL = $approval
$env:GRID_WORKER_BUILD_BUNDLE = $zip
$env:GRID_CPU_SLOTS = "1"
$env:GRID_MEMORY_MIB = "512"
$env:GRID_EXECUTION_TIMEOUT = "90s"
$env:GRID_PARTICIPATE = "true"
go run ./cmd/worker
```

## Submit and inspect

For the Node.js sample, compare the downloaded bytes with [the expected module](../examples/build/node.expected.js). For the other four profiles, inspect the expected artifact name, zero build exit code and verified SHA-256. If demonstrating cache reuse, submit a new job with the same approval on the same prepared worker and record the cache hit in its receipt. [Benchmark evidence](BENCHMARK_RESULTS.md#prototype-2-local-evidence)

Use a private PowerShell session on the controller. The example uses the default loopback API and token file. Use the configured local port and token file if different.

```powershell
$base = "http://127.0.0.1:55052"
$token = (Get-Content -Raw -LiteralPath ".grid/operator.token" -ErrorAction Stop).Trim()
$headers = @{Authorization = "Bearer $token"}
$p = Invoke-RestMethod "$base/v1/runtimes" -Headers $headers | ForEach-Object { $_ } | Where-Object runtime -eq 'grid.build.v1'
if (!$p) { throw "Check the controller approval" }
$body = @{
  version=1; category="software-build"
  runtime=@{adapter=@{name="grid.build";version=1};project_sha256=$p.project_sha256}
  inputs=@(@{kind="project-package";ref=$p.package_sha256})
} | ConvertTo-Json -Depth 5
$job = Invoke-RestMethod "$base/v1/workloads/specifications" -Method Post -Headers $headers -ContentType application/json -Body $body
Invoke-RestMethod "$base/v1/jobs/$($job.job_id)/tasks" -Headers $headers
```

Use `POST /v1/jobs/{job_id}/cancel` to stop an active build. The agent checks ownership about once per second and stops the container on cancellation or lost ownership. Lease expiry and cancellation fence reports independently. Read `GET /v1/tasks/{task_id}/result` after completion. A succeeded job means a receipt committed. **Check build.exit_status for build success.** Both stdout and stderr are base64, capped at 8 KiB each. A successful build includes a single nonempty artifact up to 240 KiB. Download through `GET /v1/tasks/{task_id}/artifacts/{name}` and compare SHA-256 against the receipt. No generated program is run on the host.

When the job has succeeded, download the output without running it. The output path is unique to the job.

```powershell
$tasks = Invoke-RestMethod "$base/v1/jobs/$($job.job_id)/tasks" -Headers $headers
$task = $tasks[0].id
$result = Invoke-RestMethod "$base/v1/tasks/$task/result" -Headers $headers -ErrorAction Stop
$result.build.exit_status
$result.cache_hit
if ($result.build.exit_status -ne 0) { throw "Read the base64 build logs in the receipt" }
$name = $result.artifact.name
if ($name -notin "grid.jar","libgrid.a","grid.a","grid.js") { throw "Unexpected artifact" }
$out = Join-Path $HOME "$($job.job_id)-$name"
Invoke-WebRequest "$base/v1/tasks/$task/artifacts/$name" -Headers $headers -OutFile $out -ErrorAction Stop
if ((Get-FileHash -Algorithm SHA256 -LiteralPath $out).Hash -ne $result.artifact.sha256) { throw "Checksum mismatch" }
```

## Limits and cache

CPU is 10, 50 or 100 percent of one core. RAM is a power of two from 512 through 4096 MiB within the worker limit. Deadline is 1–300 seconds, also bounded by worker timeout and lease. Each non-root container gets 64 PIDs, no external network, no extra capabilities, a read-only root and read-only ZIP. Scratch filesystems are bounded to 64 MiB for the project, 4 MiB for temporary files and 1 MiB for output. Large projects can exhaust scratch space before reaching their archive limit.

The worker caches one verified successful artifact and its receipt metadata per profile. A second submission with a new job ID can return `cache_hit=true` with the original artifact and empty stdout and stderr. [Execution logs](EXECUTION_MONITORING.md) belong to the original task. The monitoring runner changes the cache key, so expect a cold build after upgrading. The cache trusts the local owner account and reserves 786,496 bytes per prepared build profile for the entry and atomic replacement. It never mounts a shared writable dependency cache. Stop the worker and run `go run ./cmd/worker runtime clean $kind` to remove its prepared tag, receipt and build cache. Re-prepare before restarting. Remove approval settings and set participation to false to disable.

If Docker reports unconfirmed cleanup, pause the worker and let the daemon finish outstanding operations. A timed-out create can leave a stopped container. Inspect `docker ps -a --filter name=grid-runtime-probe-` and `docker ps -a --filter name=grid-build-`. Use the profile cleanup command above with the original worker state before preparing again. Never prune the entire Docker installation.

See [Prototype 2 state](PROTOTYPE_2_STATE.md) for the measured cold and warm times and test scope.
