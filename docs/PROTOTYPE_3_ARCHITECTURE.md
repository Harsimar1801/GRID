# GRID Prototype 3 · Distributed application execution

The first supported application is `grid.sum.v1`. It computes a reduction tree over a managed CSV with a numeric column named `value`. Every source task and every join runs on an eligible worker. A versioned controller definition determines the work. Existing jobs keep their original submission, approval and execution paths. Phase 64 adds ordered video assembly and opt-in image batching through the same execution queue. [Distributed media decision](adr/0051-distributed-media.md)

Phase 65 reuses the queue for approved C/C++ translation units followed by a linker task, and for approved Blender frame ranges followed by an ordered ZIP task. The sink retrieves immutable predecessors through the existing authenticated input stream. [Operator setup](DISTRIBUTED_BUILD_RENDER.md) · [ADR 0052](adr/0052-distributed-build-render.md)

Phase 66 adds approved matrix blocks, numerical integration sweeps, nonoverlapping Monte Carlo streams and explicitly declared project graphs. Project nodes use the existing Python, Java or native sandbox. Terminal values are combined by a fixed reducer. [Developer guide](PARALLEL_WORKLOADS.md) · [ADR 0053](adr/0053-parallel-compute.md)

```mermaid
flowchart LR
  CSV[Verified CSV] --> A[Source 0]
  CSV --> B[Source 1]
  CSV --> C[Source 2]
  CSV --> D[Source 3]
  A --> E[Join 4]
  B --> E
  C --> F[Join 5]
  D --> F
  E --> G[Sink 6]
  F --> G
```

Edges represent verified data dependencies routed through the controller. They grant no peer network access. Independent nodes can run concurrently and a ready branch can advance before unrelated branches finish.

## Execution contract

- A compiled [decomposer](../internal/application/graph.go) selects the existing predefined operation and turns a verified partition manifest into nodes. Validation requires a source prefix, earlier unique ordered dependencies, a single sink, at most 16 predecessors per node and 256 nodes including joins. An odd leftover is carried to the next level once. A single partition is its own sink. Empty sources are rejected.
- Migration [034](../internal/postgres/migrations/034_application_graph.sql) adds application identity, dependencies and per-node attempt ceilings. Parent submission, result manifest, children and idempotency digest commit atomically. PostgreSQL owns the graph. The scheduler polls for ready nodes without a separate in-memory frontier. Dependency readiness and execution authorization are separate conditions.
- The existing adaptive queue checks worker health, available CPU and memory, owner contribution limits, predefined operation support and checkpoint protocol compatibility. Placement can change until the fenced lease is issued. All nodes in this version share one approved runtime and resource floor. No new worker binaries, network grants or image approvals are inferred.
- The worker receives an ordinary `csv.aggregate` task. Original partitions use the existing object storage and range verifier. Each join consumes predecessor successes from this job in ascending ordinal order. The controller verifies the attempt receipts, serializes exact subtotals into a small CSV, pins the bytes and SHA-256 at first lease and rechecks on retry. The same authenticated input stream checks task ownership and deadline before transfer. A derived CSV is limited to 2 KiB. Existing structured receipt storage and job lifetime apply. There is no public intermediate bucket.
- A join report must agree with the exact sum of its inputs. Decimal subtotals must fit the adapter's 64-byte numeric field without rounding. The sink exposes a decimal string. The existing result and artifact APIs verify the full manifest and process only original rows' summaries, preserving counts, minima, maxima and weighted mean. Execution timings and receipt digests may differ across runs.
- The standard worker isolation and private transport apply on LAN, loopback and optional [Tailscale](TAILSCALE_PRIVATE_TRIAL.md). This phase adds no listeners, network setup, service discovery or arbitrary code path. See [ADR 0050](adr/0050-distributed-application-graphs.md) and [execution guarantees](adr/0020-execution-consistency.md).

## Operator example

Use a disposable development cluster from the [local setup](../README.md) with migration 034 applied, object storage ready, and two consenting workers configured for isolated dataset execution. Use the existing operator bearer token on the controller. The example assumes a local HTTP operator endpoint in `GRID_HTTP_ADDR` and the token already loaded in `GRID_TOKEN`. Keep the operator endpoint local. This example uses PowerShell 7.

```powershell
$base = "http://$env:GRID_HTTP_ADDR/v1"
$headers = @{Authorization = "Bearer $env:GRID_TOKEN"}
$file = New-TemporaryFile
$csv = "$($file.FullName).csv"
Move-Item -LiteralPath $file.FullName -Destination $csv
try {
  (@("value") + (1..8)) | Set-Content -LiteralPath $csv -Encoding utf8NoBOM
  $source = Invoke-RestMethod -Method Post -Uri "$base/datasets?name=tree&format=csv" -Headers $headers -Form @{file=(Get-Item -LiteralPath $csv)}
} finally { Remove-Item -LiteralPath $csv }
$body = '{"kind":"grid.sum.v1","fan_in":2,"max_records":2,"checkpoint_records":1,"join_attempts":2,"policy":{"max_attempts":3,"min_cpu":10,"min_ram_mib":64}}'
$headers["Idempotency-Key"] = [guid]::NewGuid().ToString()
$job = Invoke-RestMethod -Method Post -Uri "$base/datasets/$($source.id)/applications" -Headers $headers -Body $body -ContentType application/json
$uri = "$base/jobs/$($job.job_id)"
$headers.Remove("Idempotency-Key")
Invoke-RestMethod -Uri "$uri/application" -Headers $headers
```

Repeat the last command to inspect progress. Reuse the original key only when retrying the same submission. The graph response lists zero-based ordinals, task IDs, parent ordinals, dependency waits, states, attempt counts, limits and available receipt hashes. After success expect seven completed tasks and sum `36`. Use `GET /v1/jobs/{id}/result` for eight records and exact mean `9/2`. Task receipts are available through `GET /v1/tasks/{id}/result`. These are operator routes.

## Failure handling

Use `POST /v1/tasks/{id}/cancel` to cancel a task and its pending descendants. Other branches can finish. Use `POST /v1/jobs/{id}/cancel` to stop the whole application. The existing ownership and sandbox stop mechanisms apply. A failed or cancelled graph has no successful final result.

Each assignment consumes an attempt. The default budget is three, with a maximum of ten. Joins may use a smaller budget. Retry delay and failure classification follow the existing queue. A disconnect does not revoke a live lease. After expiry, a compatible worker can reclaim work under a new attempt and higher fence. Source tasks restore a validated batch prefix where available. Small joins restart from their immutable inputs. Successfully committed siblings survive. Controller restart requires no graph reconstruction. Execution can repeat, with at most one committed success per task.

Graph validation costs O(V + E) for V nodes and E dependencies. The bounded sum planner sorts carried ordinals at each level. Readiness queries use the existing unique job and ordinal index. The parent lock serializes short execution writes. Queue scans, receipt verification and final summary reconstruction remain controller costs. Standard ETA estimates do not model the graph critical path. Performance and physical deployment are unverified.

[Verification state](PROTOTYPE_3_STATE.md)
