# 0038 · Task-scoped observation of private runtime jobs

Accepted for private Prototype 2 testing on 2026-12-16.

## Context

The console journal lists lifecycle timestamps. Waiting for a result hides diagnostics during slow builds and can lose them on cancellation. The runner's stdout also carries structured results and, for video, binary artifacts. Forwarding Docker output directly would disclose unrelated data. Workers have no operator credentials. Programs run with network disabled.

## Decision

Use one additional outcome on the existing private mTLS `Report` RPC. Send small typed batches through a bounded sender. Reuse the ordered locks and final database deadline check in [ADR 0020](0020-execution-consistency.md). Accept observations only for a running attempt with a live registration and matching worker, task, session, lease, attempt and fence. Accept the last matching batch again without appending twice. A newer registration cannot resume the old attempt. Observations cannot commit results, advance progress, renew ownership or invoke commands.

Keep the approved fixed runners in charge of process launch. A common helper inside Linux containers reads the existing per-stage output files with positional reads and reports cgroup usage. It uses a dedicated framed channel on runner stderr. Discard unframed host and interpreter diagnostics. Retain the separate stdout protocol and artifact checks. Only validated observation fields enter storage. Apply line redaction before transmission and at the database boundary. Keep build logs out of reusable cache entries. This changes the build cache key.

Migration 028 provides a per-task sequence head and bounded PostgreSQL journal. Record authoritative state changes, video progress and attempt failures in their original transaction. Sample writes use the same serialized head. This avoids incorrectly treating a global sequence allocation as commit order. Keep the head after retention and send gap markers when necessary. Existing runtime tasks get their current state when upgraded.

Expose an operator-only Server-Sent Events endpoint on the existing loopback HTTP service. Check both job and task. Restrict concurrent streams and avoid a dedicated database connection per reader. Fetch small pages, periodically end the request to reauthenticate, and resume from the last consumed cursor. Use the existing authenticated cancellation endpoint. There is no interactive input, host log browser, remote shell or new listener.

## Consequences

- PostgreSQL remains authoritative for execution. Loss of worker observations can leave an incomplete history. Committed events are replayable within retention. Result receipts and output artifacts have independent lifetimes.
- Per-task serialization adds database work. The queue discards excess output instead of allowing a slow consumer to block a workload. The lease watchdog continues independently. Server-side subscription limits and polling cadence bound the read load.
- The private cluster still has a single trusted operator role. It can read every job. Workloads have no read API or injected credentials. Do not use this as a multi-tenant authorization scheme.
- Logs, usage and exit messages come from the worker. Treat them as untrusted. Sensitive-data heuristics can miss deliberately transformed content. Review all programs and inputs. Keep secrets out of jobs.

[Operator guide and limits](../EXECUTION_MONITORING.md) · [Runtime scheduling](0037-runtime-placement.md)
