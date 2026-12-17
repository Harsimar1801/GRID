# GRID Prototype 2 local demonstration

Run one dataset job and one approved matrix multiplication on a Windows workstation with Docker Desktop in Linux container mode. Both jobs use a real local controller and a separate worker process. The [physical trial plan](MULTI_DEVICE_TEST_PLAN.md) covers multiple computers and remains pending. Use the [example catalog](../examples/README.md) for other runtimes.

## 1. Prepare a disposable cluster

Use a development checkout and retain a pre-existing `.env` only if it already points to disposable local services. This guide uses the sample loopback ports 55432, 56379, 59000, 55051 and 55052. Stop other listeners on those ports before the demo. Run every command from the repository root using PowerShell with Go 1.26+ and Docker Compose v2 on PATH.

```powershell
if (!(Test-Path .env)) { Copy-Item .env.example .env }
docker compose -p grid-p2-demo config -q
if ($LASTEXITCODE) { throw "Check the local Compose configuration" }
docker compose -p grid-p2-demo up -d --wait --wait-timeout 310
if ($LASTEXITCODE) { throw "Local dependencies did not become ready" }

$demo = Join-Path $env:LOCALAPPDATA "GRID-P2-demo"
New-Item -ItemType Directory -Path $demo -ErrorAction Stop | Out-Null
icacls.exe $demo
```

Use a directory with an owner-private ACL. If the directory already exists, choose a new directory and use the same path in all three terminals. Review the Dockerfiles and their dependencies. Build both images from this checkout or use the exact images you already reviewed and loaded locally.

```powershell
$env:GOOS = "linux"
$env:CGO_ENABLED = "0"
try {
    go build -trimpath -o workloads/lines/grid-lines ./cmd/grid-lines
    if ($LASTEXITCODE) { throw "Dataset executable build failed" }
} finally {
    Remove-Item Env:GOOS, Env:CGO_ENABLED
}
docker build --network=none -t grid-lines:v1 workloads/lines
if ($LASTEXITCODE) { throw "Dataset image build failed" }
docker build -t grid-scientific:dev workloads/scientific
if ($LASTEXITCODE) { throw "Scientific image build failed" }
```

The scientific image build needs access to its pinned build inputs. Runtime jobs use the locally approved image with external networking disabled.

## 2. Prepare the profile and start the controller

In terminal A, set the owner-specific state and explicitly approve preparing the scientific image. The operation comes from the checked-in reference fixture. The controller and the worker owner independently review the resulting policy. The same workstation serves both roles in this demo.

```powershell
$demo = Join-Path $env:LOCALAPPDATA "GRID-P2-demo"
$image = docker image inspect grid-scientific:dev --format '{{.Id}}'
if ($LASTEXITCODE -or $image -cnotmatch '^sha256:[0-9a-f]{64}$') { throw "Scientific image is missing" }
$registry = Join-Path $demo "profiles.json"
@{version=1; profiles=@(@{kind="scientific"; image_id=$image})} |
    ConvertTo-Json -Depth 4 | Set-Content -Encoding ascii -LiteralPath $registry
$env:GRID_WORKER_STATE_DIR = Join-Path $demo "worker-state"
$env:GRID_WORKER_RUNTIME_REGISTRY = $registry
$env:GRID_RUNTIME_CACHE_BYTES = "2147483648"
$prepared = go run ./cmd/worker runtime prepare scientific --approve $image | ConvertFrom-Json
if ($LASTEXITCODE -or $prepared.status -ne "ready") { throw "Scientific preparation failed" }
$fixture = (Get-Content -Raw examples/scientific/operations.json | ConvertFrom-Json).multiply
$approval = Join-Path $demo "science.json"
@{worker="p2-demo"; image_id=$image; runtime_version=$prepared.version; operation=$fixture.operation;
    cpu_percent=50; ram_mib=512; timeout_seconds=30} |
    ConvertTo-Json -Depth 8 | Set-Content -Encoding ascii -LiteralPath $approval
$env:GRID_TLS_DIR = Join-Path $demo "certs"
$env:GRID_WORKER_ID = "p2-demo"
$env:GRID_CONTROLLER_RUNTIME_REGISTRY = $registry
$env:GRID_CONTROLLER_SCIENTIFIC_APPROVAL = $approval
$env:GRID_LEASE_SECONDS = "120"
go run ./cmd/grid-cert init
if ($LASTEXITCODE) { throw "Certificate setup failed" }
go run ./cmd/grid-cert issue (Join-Path $demo "worker-bundle")
if ($LASTEXITCODE) { throw "Could not issue the worker bundle" }
go run ./cmd/controller
```

## 3. Start a consenting worker

In terminal B, start within ten minutes of bundle issuance. The worker owner can stop with Ctrl+C at any time.

```powershell
$demo = Join-Path $env:LOCALAPPDATA "GRID-P2-demo"
$env:GRID_WORKER_ID = "p2-demo"
$env:GRID_TLS_DIR = Join-Path $demo "worker-bundle"
$env:GRID_WORKER_STATE_DIR = Join-Path $demo "worker-state"
$env:GRID_WORKER_RUNTIME_REGISTRY = Join-Path $demo "profiles.json"
$env:GRID_WORKER_SCIENTIFIC_APPROVAL = Join-Path $demo "science.json"
$env:GRID_RUNTIME_CACHE_BYTES = "2147483648"
$env:GRID_CPU_SLOTS = "1"
$env:GRID_MEMORY_MIB = "512"
$env:GRID_MAX_CONCURRENT_TASKS = "1"
$env:GRID_EXECUTION_IMAGE_ID = docker image inspect grid-lines:v1 --format '{{.Id}}'
if ($LASTEXITCODE -or $env:GRID_EXECUTION_IMAGE_ID -cnotmatch '^sha256:[0-9a-f]{64}$') { throw "Dataset image is missing" }
$env:GRID_PARTICIPATE = "true"
go run ./cmd/worker
```

## 4. Submit and verify

In terminal C, use the controller's private token and certificates. Each command should exit successfully. The original dataset smoke command should end with `succeeded 2/2 partitions, 5 lines`.

```powershell
$demo = Join-Path $env:LOCALAPPDATA "GRID-P2-demo"
$env:GRID_TLS_DIR = Join-Path $demo "certs"
$env:GRID_TOKEN = (Get-Content -Raw (Join-Path $env:GRID_TLS_DIR "operator.token")).Trim()
go run ./cmd/grid demo
if ($LASTEXITCODE) { throw "Dataset smoke test failed" }
$api = "http://127.0.0.1:55052"
$headers = @{Authorization="Bearer $env:GRID_TOKEN"}
$entry = Invoke-RestMethod "$api/v1/runtimes" -Headers $headers |
    ForEach-Object { $_ } | Where-Object runtime -eq "grid.scientific.v1"
if (!$entry) { throw "Scientific approval is missing from the controller" }
$id = $entry.project_sha256
$spec = Join-Path $demo "spec.json"
@{version=1; category="scientific";
  runtime=@{adapter=@{name="grid.scientific"; version=1}; project_sha256=$id};
  inputs=@(@{kind="scientific-config"; ref=$id})} |
    ConvertTo-Json -Depth 6 | Set-Content -Encoding ascii -LiteralPath $spec
$job = go run ./cmd/grid workload submit $spec --idempotency-key "p2-demo-$id" | ConvertFrom-Json
if ($LASTEXITCODE -or !$job.job_id) { throw "Submission failed" }
$jobID = $job.job_id
for ($i = 0; $i -lt 90; $i++) {
    $task = (Invoke-RestMethod "$api/v1/jobs/$jobID/tasks" -Headers $headers)[0]
    if ($task.state -in "completed","failed","cancelled") { break }
    Start-Sleep -Seconds 1
}
if ($task.state -ne "completed") { throw "Check job $jobID in the console and inspect worker runtime readiness" }
go run ./cmd/grid workload logs $jobID $task.id
go run ./cmd/grid artifact list $jobID $task.id
$result = Join-Path $demo "result.json"
go run ./cmd/grid artifact download $jobID $task.id report $result
if ($LASTEXITCODE) { throw "Verified artifact download failed" }
$actual = (Get-Content -Raw $result | ConvertFrom-Json).values
if (($actual -join ",") -ne "17,39") { throw "Unexpected matrix result" }
Get-FileHash -Algorithm SHA256 -LiteralPath $result
Remove-Item Env:GRID_TOKEN
```

The CLI also verifies the artifact checksum before publishing the download. On a repeat, use a new output filename because existing files are protected. For the console, run `npm ci` then `npm run dev`, open [the local console](http://127.0.0.1:3000), and enter the operator token in Settings. Open the job in **Workloads**, then inspect **Execution logs** and **Artifacts**.

## 5. Stop and retain evidence

Stop the worker and controller with Ctrl+C. In terminal B remove `Env:GRID_PARTICIPATE` and optionally run `go run ./cmd/worker runtime clean scientific` with the same stopped profile. Use `docker compose -p grid-p2-demo down` to retain named volumes. Keep the job ID, approved image ID, observed runtime version and artifact checksum with the review record. Keep the token and worker keys in the private local directory. [Troubleshooting](PROTOTYPE_2_TROUBLESHOOTING.md)
