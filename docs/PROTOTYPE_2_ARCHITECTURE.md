# GRID Prototype 2 architecture

[Implementation state](PROTOTYPE_2_STATE.md) · [Roadmap](PROTOTYPE_2_ROADMAP.md) · [Release review](PROTOTYPE_2_RELEASE_NOTES.md) · [Threat model](PROTOTYPE_2_SECURITY.md)

**Development scope.** A trusted operator can submit a stateless calculation to consenting enrolled workers. The signed CSV adapter computes count, sum, min, max and mean for an approved column. The [offline software build](BUILD_WORKLOADS.md), Python, C, C++ and Java adapters use owner-approved ZIPs and pinned runtime images. C, C++ and Java compile and run in separate containers. All use the existing task lifecycle. The [scientific adapter](SCIENTIFIC_WORKLOADS.md) runs one approved numerical calculation with NumPy and SciPy. The FFmpeg adapter processes one complete, checksum-pinned media file on an approved CPU worker and streams artifacts through the fenced controller. [Video workload setup and limits](VIDEO_WORKLOADS.md) [Python](PYTHON_WORKLOADS.md) · [C and C++](NATIVE_WORKLOADS.md) · [Java](JAVA_WORKLOADS.md)

## Web console

Run `npm run dev` from the repository root after `npm ci`. Open [GRID](http://127.0.0.1:3000) and enter your local operator token in Settings. See [ADR 0042](adr/0042-runtime-console.md) for permissions and limits.

1. Check **Runtime registry** for the controller's image pins, detected versions and worker preparation status. **Workers** shows each owner's contribution limits, reported hardware and runtime capabilities.
2. In **Workload studio**, choose a category and installed approval. Dataset processing reuses Create workload and offers the signed CSV summary when enabled. Other categories use approved invocations. Upload a [project ZIP](PROJECT_PACKAGING.md) to validate it or use the installed package. Uploading stores a copy on the controller. Workers still need their own reviewed copy. For Python, select a managed dataset matching the approved input hash. To check a script path, enter it and upload the archive containing that exact entry point. For video, upload the approved MP4 or use the previously stored input.
3. Check the preview and priority, then submit. Runtime jobs use one attempt. An operator can retry an uncertain HTTP submission with the same form and request key. Changing the request, leaving the form or reloading can start a new submission. Check Workloads first.
4. Open a runtime job in **Workloads**. **Execution monitor** shows retained output and live updates, stage filters, usage and cancellation. The job summary shows ETA and the history tabs show recovery. **Artifact explorer** lists retained files and checksums. **Scheduler insights** shows recent placements and estimated costs.

## Execution path

```mermaid
flowchart LR
  UI["Loopback operator CLI or console"] -->|Bearer authentication| C["Controller"]
  CA["Controller-approved registry and invocation"] --> C
  Owner["Owner consent, matching approval and local ZIP"] --> W["Enrolled worker"]
  W -->|mTLS capability reports and pull claim| C
  C -->|Claim and result fence| DB[("PostgreSQL")]
  C <-->|Verified inputs and staged artifacts| S3[("Private object store")]
  C -->|Authorized assignment and input| W
  W -->|Approved image and bounded inputs| Box["Linux container"]
  Box -->|Bounded report, logs and artifacts| W
  C -.->|Optional wakeups| Redis[("Redis")]
```

A lost connection can interrupt execution and leave a lease awaiting expiry. Only the authorized current attempt can publish a new accepted result. Runtime builds can promote a committed receipt and seeded scientific jobs can restore a validated prefix under an explicit retry policy. [Recovery and consistency](RUNTIME_RECOVERY.md)

### Signed CSV adapter

The following diagram and table describe the original signed CSV adapter. Runtime ZIP storage, live event streams, and managed artifact publication appear in their own sections below.

```mermaid
flowchart LR
  K[Offline reviewer] -->|signed manifest| C[Controller]
  K -->|owner installs and pins| W[Worker]
  U[Operator] -->|authenticated workload request| C
  C -->|job and digest| DB[(PostgreSQL)]
  W -->|mTLS poll with digest| C
  C -->|filter then score| DB
  C -->|fenced assignment| W
  S[(Object storage)] -->|partition ranges| C
  C -->|authorized input stream| W
  W -->|verify package and image| D[Local CPU sandbox]
  D -->|bounded result| W
  W -->|fenced report| C
  C -->|verified artifact| U
```

| Boundary | Implemented contract |
| --- | --- |
| Submission | Operator bearer authentication and existing origin checks cover `POST /v1/workloads` and `GET /v1/runtimes` when storage is configured. Unknown runtime names and fields fail. The managed dataset ID selects the input. `policy` uses the existing priority, retry and minimum resource rules. Use `Idempotency-Key` for retries. |
| Dataset compatibility | `dataset.predefined.v1` takes the existing typed `operation` and partition controls. The original dataset and line-count routes still work. Dataset-only workers send no project digest. Project opt-in does **not** remove a worker's ordinary dataset capability. |
| Runtime adapter | `internal/project` compiles the closed `grid.cpu.v1` schema into a canonical `csv.aggregate` operation. Requests select an installed digest and cannot replace the operation. Version 1 fixes the input/output grants, isolation and planner defaults. An adapter requiring different semantics needs a new runtime ID, validation and compatibility tests. |
| Packages and dependencies | One signed JSON envelope per process, at most 16 KiB. Pin a reviewed local Docker image by immutable full image ID. Runtime and dependencies are built offline into that image. No package manager, executable download or network resolution occurs during execution. |
| Capability discovery | After the sandbox probe, `ClaimRequest.project_sha256` advertises the installed digest. The controller checks the worker ID against the local signed list, the digest and predefined capability. Registration resets the previous poll. Runtime counts include recent online pollers and busy reporters. Counts are observations and may include occupied slots. |
| Placement and ETA | Migration 019 records the last accepted worker advertisement and the immutable job binding. Job selection and adaptive candidate selection filter the digest before scoring. Health, battery policy, CPU, RAM, slot, expiry and checkpoint constraints still apply. ETA excludes incompatible capacity. With no compatible poller, pending work stays durable. |
| Execution | `Assignment.project_sha256` binds the wire adapter to the approved package. The worker checks its identity, executor image, digest and exact operation before starting. Only then does it invoke the [existing sandbox](ISOLATION.md). It uses non-root Linux containers, restricted mounts, bounded resources and disabled network. The worker never receives storage credentials from the controller. |
| Logs and outputs | `GET /v1/console/activity?job=<id>` provides the last 256 entries per section for attempts, checkpoints and recovery. Host logs remain local. No raw container stdout, data or secrets are forwarded. `GET /v1/jobs/<id>/artifact` verifies receipts and order and returns the aggregated JSON with `X-Checksum-SHA256`. |
| Cancellation and recovery | `POST /v1/jobs/<id>/cancel` and the task cancel route use existing transactional state transitions. Cancellation fences late reports. Local termination follows normal worker cancellation and timeout behavior. Expired attempts use bounded retries. Compatible committed batch checkpoints can resume on another approved worker. Recovery never transfers process memory. |
| GPU | Existing inventory is informational. The runtime has no GPU permission. Future adapters must prove device compatibility and enforced quotas before scheduling. Unknown metadata confers no grant. |

PostgreSQL remains authoritative for jobs, tasks, leases, attempt ordinals, checkpoints and receipts. Redis supplies optional wakeups. Project identity participates in the idempotency digest. Existing submissions omit the new empty field to preserve their previous hashes. Execution may repeat. [Fencing](adr/0020-execution-consistency.md) limits accepted commits. A trusted worker can still return incorrect data.

## Versioned workload contract

The operator can submit a specification with `POST /v1/workloads/specifications`, discover registered adapter versions with `GET /v1/workload-adapters`, and read the effective specification with `GET /v1/jobs/{id}/workload`. These routes use the existing operator authentication and origin checks. Legacy submission, inspection and worker APIs retain their existing shapes. `GET /v1/runtimes` remains the source for live worker counts and the installed approval digest.

```json
{
  "version": 1,
  "category": "dataset",
  "runtime": {
    "adapter": {"name": "dataset.predefined", "version": 1},
    "compatibility": {"environment": "linux-container"}
  },
  "resources": {"min_cpu_percent": 50, "min_ram_mib": 128},
  "inputs": [{"kind": "dataset", "ref": "<managed dataset UUID>"}],
  "execution": {"operation": {"kind": "csv.aggregate", "column": "amount"}},
  "outputs": [{"kind": "job-artifact"}],
  "timeout": {"mode": "worker-lease"},
  "retry": {"max_attempts": 3, "base_delay_seconds": 1},
  "priority": 10,
  "permissions": {"network": false, "host_filesystem": false}
}
```

| Field | Version 1 behavior |
| --- | --- |
| `version`, `category`, `runtime.adapter` | Version 1 requires an exact adapter name and version in the selected category. Categories are `dataset`, `python`, `c-cpp`, `java`, `software-build`, `video` and `scientific`. Dataset, owner-approved Python, C, C++, Java, [software build](BUILD_WORKLOADS.md), [video](VIDEO_WORKLOADS.md) and [scientific](SCIENTIFIC_WORKLOADS.md) adapters are registered. |
| Runtime compatibility | `linux-container` is the execution environment, including Linux containers on Windows workers. Omit it to use the adapter default. Unsupported environments return HTTP 422. |
| `dataset.predefined` v1 | One managed dataset UUID. Uses the existing typed dataset operation and optional `max_records`, `checkpoint_records` and `partition_profile` planner settings. |
| `dataset.lines` v1 | One to 1,024 distinct `dataset-object` references under `datasets/`. No execution options. Reads the line count from the job status. The legacy object route retains its existing validation and storage behavior. |
| `grid.cpu` v1 | One managed CSV UUID and the locally approved `runtime.project_sha256`. Execution configuration comes from the signed package. An unapproved digest returns HTTP 403. |
| `grid.scientific` v1 | One `scientific-config` input with the same digest as `runtime.project_sha256`. Numeric inputs and resource limits come from the approval. Output is `scientific-result` through the task result endpoint. |
| Resource admission | Minimum CPU uses 10, 50 or 100 percent of one core. Minimum RAM uses 64, 128, 256, 512, 1024, 2048 or 4096 MiB. Omitted or zero values use the existing 10 percent and 64 MiB defaults. Worker consent and sandbox limits still apply. |
| Outputs and permissions | Output is implied by the adapter. If supplied, it must match `job-artifact` for managed jobs or `line-count` for line jobs. Use the existing authenticated result APIs. Network and host filesystem permissions must be false. Input access is read-only and scoped to the current assignment. |
| Timeout and retry | `worker-lease` uses the earlier of the local execution deadline and the lease bound. Attempts are 1–10. Datasets default to three. Other runtime invocations default to one and require `retry.side_effect_free: true` for additional attempts. Base delay is 1–3600 seconds, default 1. |
| Recovery | The read-only class describes effective restart, build-stage or application-level recovery. [Runtime recovery](RUNTIME_RECOVERY.md) covers the new policy, migration 030, claim-time restoration and stage tracking. See [ADR 0040](adr/0040-runtime-recovery.md). |

The submission response includes the job ID and a `Location` header. Version 1 rejects unknown request fields and unsupported adapter versions. Use the same `Idempotency-Key` for an equivalent request across the old and new routes. The persisted specification contains the effective record limits for new managed jobs. Actual partitions and byte ranges remain in task manifests. For jobs created before migration 020, the read API builds the specification from durable job and task data and omits unknown planner settings. Historical line input references are listed in key order.

## Operator command-line client

The GRID CLI uses the private operator API for cluster overview, runtime inventory, workload operations, log replay and verified artifact downloads. Windows and Linux use their local credential protection mechanisms. [CLI guide](CLI.md) · [ADR 0041](adr/0041-operator-cli.md)

## Managed workload artifacts

The existing operator API exposes job-and-task-scoped manifests and verified attachment downloads. PostgreSQL reserves storage quota and controls publication. The existing mTLS stream publishes media atomically with its result. Smaller outputs are materialized from verified receipts when requested. [Operator guide](ARTIFACTS.md) · [ADR 0039](adr/0039-workload-artifacts.md)

## Live execution monitoring

[Execution monitoring](EXECUTION_MONITORING.md) covers the private general-purpose adapters. The worker sends bounded observations through the existing fenced Report RPC. PostgreSQL stores a task journal independently of result receipts. An authenticated operator can follow one job/task pair using Server-Sent Events, reconnect from a cursor and cancel through the existing endpoint. The signed CSV path retains the original activity view. [ADR 0038](adr/0038-execution-monitoring.md)

## Runtime placement

[Runtime-aware scheduling](RUNTIME_SCHEDULING.md) extends each computational approval with optional worker IDs and a CPU architecture. The digest covers these choices. Worker inventory, hardware reports, recent polls and same-approval performance history supply the scheduler. PostgreSQL commits the decision with the fenced claim. [ADR 0037](adr/0037-runtime-placement.md)

## Worker runtime inventory

Worker owners can prepare locally approved Python, GCC, Clang, Java, FFmpeg and NumPy/SciPy images and report their availability through the controller. Preparation uses a pinned preloaded image and a fixed isolated version probe. Inventory is independent of dataset job admission. See [runtime profile setup and APIs](RUNTIME_PROFILES.md) and [ADR 0028](adr/0028-worker-runtime-profiles.md).

## Sign and run a local project

Use a disposable private lab and the [local setup](../README.md#run-a-local-cluster). Prepare the [reviewed Linux image](ISOLATION.md) and [worker certificate](LOCAL_TLS.md) for the same explicit `GRID_WORKER_ID`, here `cpu1`. Use the existing controller storage and worker resource settings. Do not enable host startup or share the signing seed, operator token, private keys or database settings.

Use loopback for local tests. For a private LAN, use the [existing worker listener and TLS setup](PHYSICAL_CLUSTER_SETUP.md) with a literal RFC 1918 IPv4 address. Project workers reject public controller addresses. The controller requires a matching authenticated worker identity and a direct loopback or private IPv4 peer before accepting a project advertisement. Do not use a forwarding proxy. The address check does not establish the identity of the endpoint behind a proxy.

**Reviewer.** Build the offline tool from the repository root. Work in a private, owner-only directory outside the checkout. The example uses PowerShell with a reviewed image already present. For separate machines obtain the reviewed image ID from the target installation. A different build may have a different ID.

```powershell
$private = Join-Path $HOME "grid-review"
New-Item -ItemType Directory -Path $private -ErrorAction Stop | Out-Null
go build -o "$private\grid-project.exe" ./cmd/grid-project
$tool = "$private\grid-project.exe"
$public = & $tool keygen "$private\review.key"
$image = docker image inspect grid-lines:v1 --format '{{.Id}}'
$manifest = [ordered]@{runtime="grid.cpu.v1";image=$image;column="amount";workers=@("cpu1")}
$manifest | ConvertTo-Json -Compress | Set-Content "$private\manifest.json" -Encoding ascii
Get-Content "$private\manifest.json"
```

Check the worker list, image and column before signing. Reuse the protected seed for later approvals. Creation refuses to overwrite existing output files. On Windows, restrict the directory ACL to the reviewer. Keep the seed offline.

```powershell
& $tool sign "$private\review.key" "$private\manifest.json" "$private\approval.json"
& $tool verify $public "$private\approval.json"
$public
```

Copy only `approval.json` to each accepting controller and worker, for example to `$HOME\grid-approval.json`. Authenticate the public key and approved digest independently with the reviewer. Inspect the manifest before installing it. The file uses ordered fields `runtime,image,column,workers`. Up to 64 distinct worker IDs are accepted. The column is a 1–64 character ASCII identifier. The signature covers the literal domain `GRID project approval v1`, one zero byte and the compact Go JSON encoding of the manifest. The project ID is the SHA-256 of those same bytes followed by the 32 raw public key bytes. Changing the signer, worker order, column or image changes the ID.

**Controller terminal.** Set only the controller approval path and the independently verified public key. No new listener is needed.

```powershell
$env:GRID_PROJECT_SIGNER = Read-Host "Trusted public key in hex"
$env:GRID_CONTROLLER_PROJECT = "$HOME\grid-approval.json"
go run ./cmd/controller
```

**Worker terminal.** Use the TLS directory for the enrolled identity. Confirm the local CPU and memory limits before explicitly participating.

```powershell
$env:GRID_WORKER_ID = "cpu1"
$env:GRID_TLS_DIR = ".grid/worker"
$env:GRID_PROJECT_SIGNER = Read-Host "Trusted public key in hex"
$env:GRID_WORKER_PROJECT = "$HOME\grid-approval.json"
$env:GRID_EXECUTION_IMAGE_ID = docker image inspect grid-lines:v1 --format '{{.Id}}'
$env:GRID_CPU_SLOTS = "1"
$env:GRID_MEMORY_MIB = "128"
$env:GRID_MAX_CONCURRENT_TASKS = "1"
$env:GRID_PARTICIPATE = "true"
go run ./cmd/worker
```

**Operator terminal.** Use the local operator token, a managed CSV with header `amount` and numeric rows, and the [dataset upload API](DATASETS.md). For the default loopback address and local token file, run the following. Use a fresh idempotency key for a different request.

```powershell
$base = "http://127.0.0.1:55052/v1"
$headers = @{Authorization="Bearer $((Get-Content .grid/operator.token -Raw).Trim())"}
$runtime = Invoke-RestMethod "$base/runtimes" -Headers $headers
$cpu = $runtime | Where-Object runtime -eq "grid.cpu.v1"
if (!$cpu -or !$cpu.reporting_workers) { throw "Wait for an approved worker poll" }
$dataset = Read-Host "Uploaded CSV dataset UUID"
$body = @{runtime=$cpu.runtime;project_sha256=$cpu.project_sha256;dataset_id=$dataset} | ConvertTo-Json
$headers["Idempotency-Key"] = [guid]::NewGuid().ToString()
$job = Invoke-RestMethod "$base/workloads" -Method Post -Headers $headers -ContentType application/json -Body $body
$id = $job.job_id
Invoke-RestMethod "$base/jobs/$id" -Headers $headers
Invoke-RestMethod "$base/console/activity?job=$id" -Headers $headers
```

Once the state is `succeeded`, download with `Invoke-WebRequest "$base/jobs/$id/artifact" -Headers $headers -OutFile "$id.json"`. For rows 2 and 4, expect count 2, sum 6 and mean 3. To cancel unfinished work use `Invoke-RestMethod "$base/jobs/$id/cancel" -Method Post -Headers $headers`.

## Signed CSV operating limits

- Without an approval path each process remains dataset-only. Invalid configured approvals fail startup for participating processes. The controller rejects unavailable approvals with HTTP 403. An authenticated worker advertising an unmatched digest retains only its dataset eligibility.
- Keep the signed file and pin across restarts. Configuration is loaded at startup. Changing the approval blocks new claims for the old package after restart. It does not revoke a live lease. Cancel affected jobs, revoke affected credentials and stop the worker before rotating trust. To opt out, stop the worker, remove its project settings and set `GRID_PARTICIPATE=false`.
- Upgrade the controller and apply migrations before opting in workers. Keep older controllers off the upgraded database. Old workers can continue requesting dataset work. A rollback needs a tested backup and no outstanding project work.
- The signer list uses worker IDs within the trusted enrollment domain. Avoid reissuing IDs to other owners. General-purpose ZIP storage and desktop runtime consent follow their separate policies. [Package workflow](PROJECT_PACKAGING.md) · [Desktop runtime setup](DESKTOP.md#runtime-setup)
- See the [roadmap](PROTOTYPE_2_ROADMAP.md) for the physical and security gates before broadening runtime support.
