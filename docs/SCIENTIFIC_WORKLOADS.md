# Scientific computing on a private GRID worker

[Runtime scheduling](RUNTIME_SCHEDULING.md) requires matching `GRID_CONTROLLER_RUNTIME_REGISTRY` and `GRID_WORKER_RUNTIME_REGISTRY` pins, fresh hardware and runtime reports, and a prepared local profile. The single-worker examples below can optionally use an approved group with `additional_workers`.

`grid.scientific.v1` runs one predefined CPU calculation on one consenting worker. The operator selects an exact approval by digest. All numbers, including random seeds, travel inside the approved configuration. This adapter accepts no packages, user functions, formulas, shell commands or network locations.

## Choose one operation

Use the [checked-in operation fixtures](../examples/scientific/operations.json) to reproduce the examples without hand-entering numbers. Copy one entry's `operation` into the approval and compare the downloaded report's `values` with that entry's reference. The [local demo](PROTOTYPE_2_DEMO.md) uses the two-row matrix fixture.

Use exactly one of these objects as the `operation` field of the approval. Each example matches the container benchmark. The result's `values` array follows the order below.

| Operation JSON | Meaning | Reference values |
| --- | --- | --- |
| `{"multiply":{"left":[[1,2,3],[4,5,6]],"right":[[7,8],[9,10],[11,12]]}}` | Dense matrix product, flattened in row-major order | `[58,64,139,154]` |
| `{"integrate":{"function":"sin","bounds":[0,3.141592653589793]}}` | Definite integral by adaptive quadrature. Choices are `sin` in radians, `square` for x² and `gaussian` for exp(−x²) | `[2]` |
| `{"statistics":{"values":[4,1,3,2]}}` | Mean, population variance, median, minimum, maximum | `[2.5,1.25,2.5,1,4]` |
| `{"solve":{"matrix":[[3,1],[1,2]],"rhs":[9,8]}}` | Solution vector of a square linear system | `[2,3]` within floating-point tolerance |
| `{"monte_carlo":{"seed":42,"samples":1000000}}` | Estimate π using uniformly sampled unit-square points. Returns the estimate and quarter-circle hit count | `[3.140756,785189]` |
| `{"optimize":{"coefficients":[1,-4,5],"bounds":[-3,4]}}` | Minimize ax² + bx + c on a closed interval using a bounded derivative root or an endpoint. Returns x and the objective | `[2,1]` |

The entire approval must fit in 8,192 bytes, including whitespace, and the canonical form must fit too. Inputs are finite, with absolute value at most 1,000,000. Each matrix dimension is 1–32. Statistics takes 1–1,024 values. Integration and optimization take strictly increasing bounds within [−100,100]. The quadratic coefficient a must be at least 0.000001. The worker rejects singular systems and condition numbers above 10¹⁰. Monte Carlo takes an explicit unsigned 32-bit seed including zero and 1–10,000,000 samples. The vectorized generator processes at most 65,536 samples per batch.

## Prepare the scientific runtime

Start from an [enrolled local installation](../README.md#run-a-local-cluster) with a reviewed [dataset image](ISOLATION.md) and a private Linux Docker engine. Windows workers can use Docker Desktop with Linux containers. Use the same worker state directory throughout. Set `GRID_WORKER_ID` to the identity on the worker certificate. An owner who approves preparation can run the following from the repository root. Only the image build downloads dependencies. Review the [base image](../workloads/scientific/Dockerfile) and [wheel hashes](../workloads/scientific/requirements.txt) first.

```powershell
if (!$env:GRID_WORKER_ID) { throw "Set the enrolled worker ID first" }
docker build -t grid-scientific:dev workloads/scientific
if ($LASTEXITCODE) { throw "Build failed" }
$image = docker image inspect grid-scientific:dev --format '{{.Id}}'
if ($image -cnotmatch '^sha256:[a-f0-9]{64}$') { throw "Image missing" }
$dir = Join-Path $HOME "grid-scientific"
New-Item -ItemType Directory -Path $dir -ErrorAction Stop | Out-Null
$registry = Join-Path $dir "registry.json"
@{version=1; profiles=@(@{kind="scientific"; image_id=$image})} |
    ConvertTo-Json -Depth 4 | Set-Content -Encoding ascii -LiteralPath $registry
$env:GRID_WORKER_RUNTIME_REGISTRY = $registry
$env:GRID_RUNTIME_CACHE_BYTES = "2147483648"
$cap = go run ./cmd/worker runtime prepare scientific --approve $image | ConvertFrom-Json
if ($LASTEXITCODE -or $cap.status -ne "ready") { throw "Preparation failed" }
$approval = Join-Path $dir "approval.json"
@{worker=$env:GRID_WORKER_ID; image_id=$image; runtime_version=$cap.version;
  operation=@{monte_carlo=@{seed=42; samples=1000000}};
  cpu_percent=100; ram_mib=512; timeout_seconds=30} |
    ConvertTo-Json -Depth 6 -Compress | Set-Content -Encoding ascii -LiteralPath $approval
```

Use a new owner-private directory for this example. A worker with other approved profiles can add the entry to its existing registry and keep its existing cache budget if sufficient. Legacy NumPy-only receipts need fresh owner preparation. The new runtime version includes both libraries, for example `2.3.5+scipy1.16.3`.

## Start the two processes

Review the registry and approval independently on both machines. Transfer those two files privately if needed. The approval contains the input data. Keep all keys and credentials with their respective owners. In the configured **controller terminal**, use the controller's local paths.

```powershell
$env:GRID_CONTROLLER_RUNTIME_REGISTRY = Join-Path $HOME "grid-scientific/registry.json"
$env:GRID_CONTROLLER_SCIENTIFIC_APPROVAL = Join-Path $HOME "grid-scientific/approval.json"
$env:GRID_LEASE_SECONDS = "120"
go run ./cmd/controller
```

In the **worker terminal** from preparation, keep the enrolled TLS settings and `GRID_EXECUTION_IMAGE_ID` for the existing dataset executor. Enable only this Prototype 2 approval. Start only with the owner's consent.

```powershell
$env:GRID_WORKER_SCIENTIFIC_APPROVAL = $approval
$env:GRID_CPU_SLOTS = "1"
$env:GRID_MEMORY_MIB = "512"
$env:GRID_EXECUTION_TIMEOUT = "60s"
$env:GRID_PARTICIPATE = "true"
go run ./cmd/worker
```

Approved limits are 10, 50 or 100 percent of one core, a power of two from 512 through 4,096 MiB and 1–300 seconds. The earlier worker or lease deadline still applies. Press Ctrl+C to stop, then clear `GRID_PARTICIPATE`. See [runtime management](RUNTIME_PROFILES.md) for cleanup.

## Submit and read the result

Use a third terminal on the controller. The input reference and approval digest are identical. Resource overrides, operation overrides and checkpoint requests are rejected. A pending job requires the matching worker, runtime preparation, sufficient available capacity and a valid session.

```powershell
$api = "http://127.0.0.1:55052"
$token = (Get-Content -Raw -LiteralPath ".grid/operator.token" -ErrorAction Stop).Trim()
$headers = @{Authorization="Bearer $token"}
$entry = Invoke-RestMethod "$api/v1/runtimes" -Headers $headers |
    ForEach-Object { $_ } | Where-Object runtime -eq "grid.scientific.v1"
if (!$entry) { throw "Controller approval missing" }
$id = $entry.project_sha256
$body = @{version=1; category="scientific";
  runtime=@{adapter=@{name="grid.scientific"; version=1}; project_sha256=$id};
  inputs=@(@{kind="scientific-config"; ref=$id})} | ConvertTo-Json -Depth 5
$job = Invoke-RestMethod "$api/v1/workloads/specifications" -Method Post -Headers $headers -ContentType "application/json" -Body $body
$jobUrl = "$api/v1/jobs/$($job.job_id)"
$jobUrl
for ($i = 0; $i -lt 90; $i++) {
    $task = (Invoke-RestMethod "$jobUrl/tasks" -Headers $headers)[0]
    if ($task.state -in "completed","failed","cancelled") { break }
    Start-Sleep 1
}
if ($task.state -eq "completed") {
    Invoke-RestMethod "$api/v1/tasks/$($task.id)/result" -Headers $headers
} else { $task | Select-Object id,state }
```

Stopping polling leaves the job in GRID. Cancel with `Invoke-RestMethod "$jobUrl/cancel" -Headers $headers -Method Post`. Jobs default to one attempt. With [explicit retry authorization](RUNTIME_RECOVERY.md), long Monte Carlo calculations can resume from a verified counter and hit count. Other operations repeat from the original input. Drain outstanding work before replacing an approval.

## Reproduce the benchmarks

On the prepared worker, use the reviewed local ID. The tests use a temporary cache. A fresh container starts for each timed iteration. The benchmark includes local policy checks, image inspection, container lifecycle, Python imports, calculation, receipt validation and cleanup. It excludes image building and preparation, controller RPC and PostgreSQL.

```powershell
$env:GRID_TEST_SCIENTIFIC_IMAGE = $image
go test -count=1 -v ./internal/workload/sciencejob ./internal/sandbox -run '^TestScientific'
go test -count=1 -timeout 180s -run '^$' -bench '^BenchmarkScientificDocker$' -benchtime=3x ./internal/sandbox
```

See the [numerical reference checks](../internal/workload/sciencejob/result.go), [independent scalar Monte Carlo implementation and benchmark fixtures](../internal/sandbox/scientific_test.go), [local measurements](PROTOTYPE_2_STATE.md#scientific-verification) and [trust boundaries](adr/0036-scientific-adapter.md).
