# Recovering private runtime jobs

General-purpose GRID jobs default to **one attempt**. Keep that default for any program that may have external side effects, depends on mutable state or has uncertain replay safety. After an ambiguous failure, inspect the receipt and reconcile any external effects before submitting again. Never use a new submission as an automatic retry.

## Allowing safe retries

For a reviewed, reproducible workload, add this field to the existing authenticated `POST /v1/workloads/specifications` JSON body.

```json
{
  "retry": {
    "max_attempts": 3,
    "base_delay_seconds": 2,
    "side_effect_free": true
  }
}
```

This example allows one initial attempt and up to two retries. The base delay doubles for each subsequent failure up to an hour. Supply an `Idempotency-Key` header and reuse it with the same request when the submission response is lost. A different policy requires a new decision and a different key. The older Python `POST /v1/workloads` route calls the field `policy` and the delay `retry_seconds`. Multiple attempts without the declaration are rejected. GRID accepts no runtime-specific commands in this policy. Keep the sandbox's network and host access restrictions in force.

### Effective recovery classes

| Read-only `recovery.class` | Behavior |
| --- | --- |
| `non-restartable` | One attempt. A lost lease or failure ends unfinished work. A verified, already saved build can still be finalized. |
| `restartable` | Python, native, Java, video and general scientific retries restart the invocation in a clean sandbox. Native and Java jobs repeat compilation. |
| `stage-resumable` | An offline build can finish publication from a verified successful build checkpoint even after a controller restart. Before that point, a worker may reuse its own verified build cache or rebuild from the approved ZIP. |
| `application-checkpointable` | Seeded Monte Carlo calculations longer than 524,288 samples can continue from a verified prefix. The existing dataset engine retains its own batch checkpoint rules. |

Dataset jobs and the signed CSV adapter keep their existing three-attempt default and partition semantics. A returned build diagnostic or program exit status is a completed report. GRID does not repeatedly run a program to obtain a zero exit code.

## Operating the recovery queue

1. Configure the [same approval and prepared profile](RUNTIME_SCHEDULING.md) on each consenting replacement. Include the worker IDs in the approved placement. Keep the exact project ZIP and any required offline dependencies available on each host. A matching runtime alone is insufficient.
2. Use the authenticated operator endpoints below. In PowerShell, reuse the local controller URL and bearer headers from the adapter guide.

   ```powershell
   $jobUrl = "$base/v1/jobs/$($job.job_id)"
   (Invoke-RestMethod "$jobUrl/workload" -Headers $headers).recovery
   $tasks = Invoke-RestMethod "$jobUrl/tasks" -Headers $headers
   $tasks[0].runtime_stages | Format-Table attempt,stage,at
   Invoke-RestMethod "$jobUrl/recovery" -Headers $headers
   ```
3. A disconnect leaves the current attempt fenced until database expiry. A replacement must obtain a new lease and higher ordinal. If no worker qualifies, the retry waits durably. A failed preparation check requests a fresh inventory. Recovery never pulls an image or installs dependencies.
4. A stage shows entry into that phase. Only a verified checkpoint can skip work. Monte Carlo restoration selects the largest valid saved sample count at claim. The event reason is `monte_carlo_prefix`. Each full nonfinal interval saves 524,288 samples when retry capacity remains or when continuing a restored prefix. A single-attempt run has no need for saved prefixes. Corrupt candidates fall back to an earlier valid prefix or an authorized clean start. No process memory is copied.
5. Wait for a terminal result and use the [artifact endpoints](ARTIFACTS.md). Expired or cancelled attempts cannot publish new results. A staged video upload may require later cleanup. A damaged committed receipt requires investigation. Operator cancellation is terminal.

## Upgrade

Drain active work, back up PostgreSQL, stop older controllers and deploy matching controller and worker builds. Migration 030 applies on startup. Older runtime jobs have no affirmative replay declaration. The migration marks **already queued general-purpose retries failed** with reason `retry_not_authorized`. Active leases, saved receipts and ordinary dataset retries remain intact. Review those failed jobs individually before resubmitting. Historical stages are unavailable before the upgrade.

[Consistency and tradeoffs](adr/0040-runtime-recovery.md) · [Dataset recovery](adr/0015-distributed-recovery.md) · [Execution monitoring](EXECUTION_MONITORING.md)
