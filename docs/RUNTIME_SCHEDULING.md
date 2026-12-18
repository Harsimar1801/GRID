# Scheduling approved computational workloads

## Enable an authorized worker group

Python, C, C++, Java, offline builds, video and scientific invocations use runtime-aware placement. Dataset partitions and signed CSV projects keep their existing [scheduling policies](SCHEDULING.md). One job of a computational adapter still represents one complete execution.

1. Review the [runtime registry setup](RUNTIME_PROFILES.md) on each machine. Set `GRID_CONTROLLER_RUNTIME_REGISTRY` on the controller and `GRID_WORKER_RUNTIME_REGISTRY` plus a nonzero `GRID_RUNTIME_CACHE_BYTES` on each participating worker. Controller and worker must pin the same image for the chosen profile. The complete worker inventory must be a subset of controller-approved profiles.
2. Start with the adapter's existing approval. For a group, include the following top-level fields alongside the operation, image, version, limits and other existing fields. Use actual enrolled IDs and the correct architecture. Omit `additional_workers` to keep a single worker. Omit `cpu_architecture` to require just a supported native host and image match.

```json
{
  "worker": "workstation-a",
  "additional_workers": ["laptop-b", "lab-c"],
  "cpu_architecture": "amd64"
}
```

3. Have every participating owner review and install the same approval. Preserve list order. Changing membership changes the digest. Review each local ZIP and prepare any Python dependency receipt. The operator cannot add workers or change requirements through the workload API.
4. Start the controller and consenting workers as in the adapter guide. Check `GET /v1/workers/{id}/runtimes` for a fresh observation. Look for `ready`, the exact version and image, `image_architecture` and `ready_approval_sha256` matching the digest at `GET /v1/runtimes`. If the profile is ready but the digest is missing, check the worker's local approval, bundle SHA-256, Python dependency receipt and host architecture. Inspect `GET /v1/workers` for health and hardware capacity.
5. Submit through `POST /v1/workloads/specifications` as before. Read `scheduling_decision` on the authenticated task endpoint. Its `runtime` object gives the profile, version, architecture, verified project size, dependency count, cache hint, storage needs, service estimate source, sample count, exclusion counts and selection reason. Candidate counts apply to the recent matching pollers considered for this decision. A job with no eligible workers stays queued and has no attempt decision yet.

## Admission and stability

The controller checks the authenticated private worker against its configured approval before accepting the offered digest. PostgreSQL compares the approved digest, task configuration, recent polls, health, pressure, active leases, CPU, RAM and task slot limits. Runtime selection requires fresh hardware and a runtime observation at most three minutes old. The host and inspected image must agree on `amd64` or `arm64`. The worker needs a prepared exact profile, full image pin, exact detected version and matching invocation evidence. This includes a verified local ZIP for project adapters and a matching offline dependency receipt for Python. Missing storage evidence excludes the worker. The staging estimate reserves room in the model for input bytes, ZIP bytes, 1 MiB of headroom and up to 64 MiB of video output. New video jobs record the validated source size. Pre-upgrade jobs with an unknown source size use the 128 MiB upper bound.

Only eligible idle candidates enter scoring. The oldest eligible poller past `GRID_SCHEDULER_FAIR_WAIT` takes precedence. The default completion-time policy keeps a nonbinding preferred worker on a contested pending task during the elastic cooldown and then requires both configured gain thresholds to switch. An ineligible preference is ignored immediately. Retries are rescored. Claims never interrupt running work. An incompatible approval cannot block the same poller's unrelated dataset work. PostgreSQL `SKIP LOCKED` can produce a completely empty polling round. Progress depends on continued polling and compatible capacity. Strict job priorities remain in force, so a continuous stream of higher-priority jobs can delay lower priorities.

## Cost model

All units are seconds and bytes. For each eligible worker, GRID estimates

`task_seconds = (preparation + input_transfer + compute + artifact_retrieval) / max(0.25, reliability)`

The scheduler reuses the [dataset network and reliability estimators](SCHEDULING.md#formulas). Transfer is input bytes divided by observed network rate plus one smoothed RPC round trip. Retrieval is estimated output bytes divided by that rate plus one round trip. The weighted network feature uses the combined byte estimate. These include worker-to-controller delivery. Project ZIPs are already on the worker. A missing runtime image or required dependency blocks admission until its owner prepares it.

For a cold start, preparation is 0.25 s plus ZIP bytes at 100 MiB/s and 0.01 s per declared dependency for local loading. A verified build-result hit uses 0.15 s plus ZIP verification. The CPU work priors below are divided by approved CPU fraction and relative benchmark rate, with a 0.1 floor for each. Relative benchmark rate is measured SHA-256 bytes/s divided by 200 MiB/s.

| Profile | Reference work | Returned size prior |
| --- | ---: | ---: |
| Python | 0.75 s + input at 50 MiB/s | 64 KiB |
| GCC or Clang | 1.5 s | 64 KiB |
| Java or cold build | 4 s | 64 KiB |
| Warm build | 0.05 s | 64 KiB |
| FFmpeg | 1 s + input at 4 MiB/s | Input size clamped to 64 KiB–64 MiB |
| Scientific | 0.75 s | 4 KiB |

These priors are heuristics. A successful identical invocation is a unit of throughput. GRID examines the last 32 closed attempts per worker and uses successful samples with the same approval and build cache class. Their mean elapsed time, less measured input transfer and the previous estimated artifact transfer, replaces the preparation-plus-compute prior. The split remains an estimate, with preparation capped at 90% of observed service. Mean structured output length or video receipt size replaces the size prior. A completed program with a nonzero tool exit can still be a successful GRID receipt. Cache hints and estimated phase durations are imperfect.

Round Robin and Least Loaded retain their existing ordering. Weighted scoring uses the same seven weights with the throughput feature normalized as `1 / (1 + preparation + compute)`. Completion Time minimizes the reliability-adjusted sum for this single task. Ties use assignment age and stable ID. The current registry caps an approved group at 16. Policy evaluation is linear in candidates with bounded approval checks. The database also reads up to 32 recent attempts per candidate. Inventory inspection and execution occur outside PostgreSQL transactions.

[Verification and benchmarks](PROTOTYPE_2_STATE.md#runtime-scheduler-verification) · [ADR 0037](adr/0037-runtime-placement.md)
