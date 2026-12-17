# Controller API

The default HTTP origin is `http://127.0.0.1:55052`. HTTP stays on loopback. Worker gRPC uses TLS 1.3 and binds to loopback by default. The [private trial mode](PHYSICAL_CLUSTER_SETUP.md) permits a specific private IPv4 bind for client-certificate-authenticated worker RPCs only. The static console expects the default local HTTP address.

## Console data

The browser console uses the bearer-protected endpoints below. HTTPS remains required for the worker gRPC connection. The console REST API uses the local HTTP listener and permits the existing local browser and desktop origins.

| Route | Data |
| --- | --- |
| GET /v1/console/overview | Worker health, telemetry and active leases, queue counts, recent and active workloads, last-minute partition commits and reassignment events. Optional `job` includes a directly linked job. |
| GET /v1/console/activity?job={id} | Up to 256 attempt records, checkpoint publications and recovery events per category. |
| GET /v1/console/decisions | Latest 100 recorded scheduling decisions. |
| GET /v1/console/benchmarks | Latest 100 successful managed runs and their comparison signatures. |
| GET /v1/console/events | Authenticated server-sent refresh hints. Sends no workload or worker payload. |

See [console architecture and measurement definitions](adr/0021-computing-console.md).

## HTTP routes

| Method and path | Access | Result |
| --- | --- | --- |
| GET /healthz | Local | 200 while the HTTP service can respond |
| GET /readyz | Local | 200 when serving and the cluster row can be read within one second. Otherwise 503 |
| GET /jobs | Local | Latest 30 job IDs, states, partition and completion counts. Results including line counts require operator access |
| GET /v1/cluster | Bearer | Persistent cluster ID and creation timestamp |
| GET /v1/workers | Bearer | Worker registrations, health, resource limits and receipt timestamps |
| PUT /v1/workers/{id}/drain | Bearer | 204 to block new tasks while existing work finishes |
| DELETE /v1/workers/{id}/drain | Bearer | 204 to clear the drain request |
| GET /v1/jobs | Bearer | Latest 30 job summaries, newest first |
| POST /v1/jobs | Bearer | Submit dataset objects. Returns 201 with job_id and Location |
| GET /v1/jobs/{id} | Bearer | Job state, partition count, committed count and lines |
| GET /v1/jobs/{id}/eta | Bearer | Current forecast, range, confidence and queue counts |
| GET /v1/jobs/{id}/eta/history | Bearer | Up to 100 stored samples after an optional integer cursor |
| GET /v1/jobs/{id}/recovery | Bearer | Durable recovery history, up to 100 events after an optional event ID |
| GET /v1/jobs/{id}/tasks | Bearer | All tasks ordered by UUID, including attempts and nullable results |
| GET /v1/tasks/{id} | Bearer | Current task state, lease expiry and [private runtime stages](RUNTIME_RECOVERY.md) without the lease secret |
| GET /v1/tasks/{id}/checkpoint | Bearer | Verified partial progress, 204 when none is available |
| POST /v1/tasks/{id}/cancel | Bearer | 204 for cancellation or a repeat. 409 for a committed or failed task |
| POST /v1/jobs/{id}/cancel | Bearer | 204 for cancellation or a repeat. 409 for a successful or failed job |

Task inspection includes the latest committed placement explanation when available. For elastic placements, `scheduling_decision.balance.action` is `initial`, `preferred`, `released` or `stolen`. The decision includes projected `transfer_seconds`. Releases and steals identify the prior preference in `from`. Steals also include `before_seconds`, `after_seconds` and `saved_seconds` for the affected pair. See [decision fields and scheduler policies](SCHEDULING.md).

The worker listing reports `overloaded` separately from connectivity and drain state. A healthy worker under pressure keeps its current lease. New assignments wait until pressure clears. After a steal, released preference claim or retry assignment, the controller requests an [ETA refresh](#job-eta) and groups signals arriving within 250 ms.

Battery-aware workers report `power_participation` in their hardware profile. A battery restriction or user pause produces DRAINING with reason `power_policy` or `participation_paused`. Battery percentage and charging remain optional. The recovery history records a power handoff with reason `power_policy` under the standard retry or retry exhaustion event. [Worker power policy](adr/0019-worker-power-policy.md)

Use authenticated `GET /v1/jobs/{id}/artifact` to download a verified final file for a succeeded managed job. The managed workload routes submit typed operations and expose partition and global results. Global results and artifact requests share two slots per controller HTTP handler and a 15-minute transfer deadline. HTTP 429 includes `Retry-After` when both slots are occupied. See the [workload API](WORKLOADS.md).

Send `Authorization: Bearer <GRID_TOKEN>` for all versioned routes. Job submission accepts one JSON object with a 512 KiB request limit. Use immutable keys in the configured bucket. Without an idempotency key each accepted submission creates a distinct job.

### Submission keys

Send one optional `Idempotency-Key` header on `POST /v1/jobs` or `POST /v1/datasets/{dataset_id}/jobs`, or set `SubmitRequest.idempotency_key` in gRPC. Use 1–128 visible ASCII characters without spaces, such as a fresh UUID per logical submission. The key is case-sensitive and shared across the cluster. Reuse the same key and inputs on retry. Identical submissions return the same job ID and HTTP 201. Conflicting parameters return HTTP 409 or gRPC AlreadyExists. Managed submission still checks the dataset and reconstructs its manifest before matching a key. See [digest and retention rules](adr/0020-execution-consistency.md#submission-keys).

```json
{"input_keys":["datasets/part-a.txt","datasets/part-b.txt"],"priority":25,"max_attempts":4,"retry_seconds":2}
```

The same optional policy fields apply to gRPC Submit. Priority ranges from 0 to 100 with higher values first. The default is 0. The attempt budget includes the initial claim and ranges from 1 to 10, default 3. The initial retry delay ranges from 1 to 3,600 seconds, default 1. Zero selects the default for either retry setting. Delays double up to one hour.

Task inspection returns the policy, attempt count, most recent attempt ID, active worker and expiry, retry time and committed result. Task state values are `pending`, `leased`, `running`, `checkpointed`, `completed`, `failed`, `retrying` and `cancelled`. Job states retain the existing queued, running, succeeded, failed and cancelled values.

With the default local operator token file, inspect the registry and existing jobs from an operator PowerShell session.

```powershell
$headers = @{Authorization = "Bearer " + (Get-Content -Raw .grid/operator.token).Trim()}
$api = "http://127.0.0.1:55052/v1"
Invoke-RestMethod "$api/cluster" -Headers $headers
Invoke-RestMethod "$api/workers" -Headers $headers
Invoke-RestMethod "$api/jobs" -Headers $headers
```

HTTP application errors use one envelope. Invalid input returns 400, missing credentials 401, denied origins 403, unknown resources 404, unsupported methods 405, incompatible states 409 and oversized bodies 413. Internal failures return a generic 500. Readiness failures return 503.

```json
{"error":{"code":"NotFound","message":"job not found"}}
```

## Batch progress

`GET /v1/tasks/{id}/checkpoint` returns 200 with `version`, `completed_batches`, `completed_records`, `input_offset`, `output_bytes`, `output_records`, `output_sha256` and `checkpoint_sha256`. The byte offset is relative to the partition, including the original CSV header once. Digests are hexadecimal. The response exposes the newest verified retained prefix and excludes the data itself. A completed task may still have a partial snapshot until cleanup. Use `/v1/tasks/{id}/result` for its final output. A missing task returns 404. A task without a valid retained prefix returns 204.

## gRPC

Workers supporting managed [batch recovery](adr/0016-batch-checkpoints.md) advertise `checkpoint_version = 1` on Claim. When an assignment contains `batch_plan`, acknowledge start and send only the remaining batches in sequence using the Report `batch` outcome with version, one-based ordinal and structured batch output. Start at `completed_batches + 1`. Each exclusive end offset is relative to the partition. Repeat the first `header_bytes` bytes for each CSV batch. Wait for acknowledgment before advancing. Reporting the last batch commits the partition. The ordinary whole-result outcomes below apply to assignments without a batch plan.

Execution-enabled workers call FetchInput after acknowledging a task start. Its request carries `task_id`, `lease_id`, `attempt_id` and `fencing_token`. The controller derives the object key from the authenticated attempt and streams at most 256 MiB in chunks up to 64 KiB. A different worker or expired lease receives FailedPrecondition. The worker checks ownership with an idempotent start report every second until execution ends. See [isolated execution](ISOLATION.md).

Claim requires `supports_fencing = true`. Each assignment returns a unique `attempt_id`, a private `lease_id` and a per-task `fencing_token` equal to the durable attempt number. Send all three unchanged with the task ID in Report and select one outcome. Send `started: true` to acknowledge execution, `checkpoint_lines` or `checkpoint_result` to save a complete scalar or structured partition result for controller finalization, `lines` for immediate completion or `failure` with the retryable flag. Direct final reports remain supported. The original active registration can replay an identical committed outcome. A new registration or departure fences earlier reports and input reads. The old lease still reserves its slot until expiry or cancellation. See [execution consistency](adr/0020-execution-consistency.md).

The [grid.v1.GridService contract](../api/grid/v1/grid.proto) runs on `127.0.0.1:55051` by default. Operator clients use Submit, Inspect and Cancel with a bearer token over verified TLS. Worker operations require a verified client certificate bound to the worker ID and an approved fingerprint. RegisterWorker consumes the first-use approval and rotates the registration session. Claim requires an active session. Report requires the worker that owns the unexpired task lease. UnregisterWorker closes the matching session.

WorkerStream is bidirectional. Send a WorkerStreamRequest carrying worker_id, session_id, a sequence starting at 1 and exactly one heartbeat or telemetry payload. Await the matching sequence acknowledgement after each committed frame. Heartbeats start immediately and repeat at the registration response's `heartbeat_interval_seconds` (default 10). They update heartbeat_at and last_seen. Session rotation resets heartbeat_at. Heartbeats and telemetry leave lease deadlines intact. The worker cancels a stalled exchange after five seconds. The server ends an idle stream after the greater of forty seconds and two heartbeat intervals plus five seconds.

The worker listing includes `health`, `health_reason`, `missed_heartbeats`, `telemetry_expired` and the persistent operator flag `draining`. Drain requests are idempotent, have no request body and return 404 for unknown workers. A timeout leaves `unregistered_at` null. See [worker health and events](adr/0014-worker-health.md) for state precedence, thresholds and recovery.

Missing worker certificates return Unauthenticated. Revoked, expired enrollment and mismatched identities return PermissionDenied. Invalid UUIDs, payloads or sequences return InvalidArgument. Stale sessions and stale leases return FailedPrecondition. During a controller drain the stream returns Unavailable, allowing reconnection. See [certificate setup](LOCAL_TLS.md).

### Hardware telemetry

Workers stream telemetry with their current registration session. The original unary ReportTelemetry RPC uses the same certificate, session and payload checks. The operator worker listing includes `hardware_profile` and `telemetry_received_at`. Both are null until the first accepted report. The receipt time uses the controller's PostgreSQL clock. The stored snapshot survives departure and controller restart. Expired hardware profiles are returned as null until refreshed.

The profile uses protobuf JSON field names in snake case. Omitted fields represent unavailable readings, and numeric zero and boolean false represent measured values. A present empty `gpus` object indicates a successful inventory with no detected devices. Byte counts and benchmark throughput are decimal strings. CPU utilization is absent until two valid counter readings are available.

## Job ETA

Use `GET /v1/jobs/{id}/eta` for a fresh forecast. All times are in seconds except the timestamp. `job_id`, `state`, `observed_at` and `elapsed_seconds` identify the observation. Elapsed time runs from submission until the sample or terminal transition.

| Fields | Reading the forecast |
| --- | --- |
| `lower_seconds`, `upper_seconds` | Approximate range for remaining execution and one managed result build |
| `remaining_seconds` | Combined estimate rounded up, null for low or unavailable confidence |
| `execution_seconds`, `aggregation_seconds` | Time to partition commit and estimated cost of one on-demand result build, rounded separately |
| `confidence`, `reason` | Use the range for low confidence. Medium and high include a point estimate. Unavailable means no forecast. Complete means zero remaining execution |
| `active_tasks`, `pending_tasks`, `recovering_tasks` | Owned tasks, pending or delayed tasks and the subset in recovery. Recovery can overlap the first two counts |
| `eligible_slots`, `min_worker_samples` | Compatible capacity including busy slots expected to free up, and the smallest worker history used for this job |
| `remaining_bytes`, `checkpoint_bytes` | Input bytes outside and inside verified prefixes of unfinished tasks. The remaining count includes provisional size hints and the current batch until publication |

Use `GET /v1/jobs/{id}/eta/history?after=0` for an array of the same objects with an additional numeric `id`. Pass the final ID as `after` for the next page. Samples are ordered oldest first. The controller keeps 360 samples per job across restarts. The sampler runs every two seconds, so a short job may have only a terminal entry. A fresh GET does not append to history. Negative or malformed cursors return 400 and unknown jobs return 404.

For `warming_up` or `variable_conditions`, display the range instead of a countdown. For `no_compatible_capacity` or `retry_budget_at_risk`, wait for a new observation. Failed and cancelled jobs have null estimates. See [forecast formulas and assumptions](adr/0017-job-eta.md).

## Recovery history

Call `GET /v1/jobs/{id}/recovery?after=0` with the operator bearer token. The response is an array ordered by increasing event ID. Continue with the final ID as `after` for this job. An empty array means no further committed events are visible. An invalid cursor returns 400 and a missing job returns 404. Use the tasks endpoint for current status, including retry deadlines and committed outputs.

Each event includes `id`, `job_id`, `task_id`, `attempt_id`, `worker_id`, `ordinal`, `event`, `reason`, nullable `retry_at` and `observed_at`. The attempt ID is public. Lease credentials and payloads are excluded.

| Event | Meaning |
| --- | --- |
| lease_retained | Worker unavailable while a matching lease is still valid |
| integrity_blocked | Ownership or checkpoint receipt mismatch requires investigation |
| retry_queued | Attempt closed and a durable retry deadline set |
| reassigned | A compatible worker claimed the retry with a new attempt |
| recovered | A retried or previously retained attempt committed a direct result |
| checkpoint_restored | A verified saved partition was finalized by the sweep or matching final report |
| retry_exhausted | Last allowed attempt failed or expired |
| permanent_failure | A non-retryable failure terminated the job |

Trusted database clients may use `LISTEN grid_recovery` for live JSON notifications. PostgreSQL broadcasts across the database. Filter on the additional `cluster_id` field and refresh the job history after reconnecting. See [recovery semantics and failure classifications](adr/0015-distributed-recovery.md).
