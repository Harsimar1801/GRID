# 0015 · Distributed recovery at partition boundaries

Accepted 2026-12-14. Extends [queue ownership](0009-task-queue.md), [verified results](0013-result-aggregation.md) and [worker health](0014-worker-health.md).

> See [ADR 0020](0020-execution-consistency.md) for current submission, session fencing, checkpoint and replay rules. Registration replacement blocks further writes from the old session.

## Decision

Keep one authoritative queue. Migration 011 exposes a PostgreSQL `recovery_queue` view of retrying tasks, including their previous worker, failed attempt, deadline for the next claim, budget and readiness. The controller can crash before or after a transaction without leaving a separate queue entry to reconcile. The task retains its original job, partition ID, pinned input manifest, operation and priority. Successful siblings never return to the ready set.

On startup and every two seconds the controller observes up to 64 previously unreported affected attempts and reconciles up to 64 actionable tasks. Each database operation has a five-second timeout. An observation failure does not prevent a reconciliation attempt. Concurrent sweeps skip locked parents and revisit unfinished work later. The sweep wakes Redis subscribers once after a batch of committed changes. Correctness and worker polling are independent of Redis.

## Ownership and failure classification

1. For a suspected or offline worker, match the current task and open attempt by task ID, attempt ID, attempt number, worker, lease and expiry. Record a retained live lease once per attempt. A broken transport, graceful departure or controller restart cannot transfer ownership before expiry.
2. A returning worker with the correct identity and live lease may finish before the database deadline. Workers cancel local execution on transport failure and normally re-register. Reconnection cannot renew an attempt. The controller still recovers expirations when the worker appears healthy, including a lost claim response or a stalled task.
3. Lock the parent before resolving an expired task. The conditional update tests the database clock again. Close the matching attempt, clear ownership, set the retry deadline or fail the task and record the event in one transaction. An expired attempt is classified as `worker_unavailable` if health is SUSPECTED or OFFLINE at reconciliation. Otherwise it is `start_timeout` before acknowledgment or `lease_timeout` after start. These labels describe observed conditions. They cannot prove the root cause of a network failure.
4. Explicit worker failures use the classification table below. A matching replay is idempotent. Changing the classification, result or outcome is rejected. An invalid or superseded lease cannot commit a result.

| Classification | Policy |
| --- | --- |
| timeout, runtime, transfer | Retry while budget remains |
| invalid_input, resource_limit | Permanent failure |
| Unspecified by an older worker | Use the existing retryable flag |
| Invalid classification or contradictory retry flag | Reject the report without changing ownership |

The initial claim consumes attempt one. Default budget is three attempts and default retry base is one second. Delay is `min(3600, retry_seconds * 2^(attempts - 1))` seconds. A permanently failed partition or exhausted budget retains the existing fail-fast policy. The job fails and unfinished siblings are fenced. Committed data remains available. Cancellation never requeues a task.

## Checkpoints and redistribution

A checkpoint covers a **complete partition**. Normal worker success commits and finalizes atomically. The gRPC checkpoint outcomes allow saving a line count or a structured partition envelope for separate finalization. Recovery compares the durable result with its immutable successful attempt and ordinal. Managed reports also match the operation, input byte count and record count at acceptance. The controller checks SHA-256 against the committed receipt before promoting a managed checkpoint. No worker is required to finalize a valid checkpoint.

An inconsistent attempt or checkpoint is held for investigation. The controller records `integrity_blocked`, skips it and continues processing valid work. Restore the receipt from a trusted backup before resuming a blocked job. An invalid checkpoint remains unpromoted if the parent terminates. Completed outputs remain subject to [download integrity checks](0013-result-aggregation.md).

When no worker qualifies, a retry remains in PostgreSQL without consuming more attempts. Each authenticated poll uses the [existing scheduler](../SCHEDULING.md). Only an eligible ONLINE worker with a free slot and matching operation capability may acquire the partition. The winner receives new attempt and lease UUIDs. A recovered original worker can qualify again. GRID does not reserve a task for an absent machine. The operator can drain an unreliable worker. Time to redistribution includes remaining lease time, sweep backlog, retry delay, priority contention, worker availability and polling latency.

## Events and limits

Use the [authenticated recovery history](../CONTROLLER_API.md#recovery-history) to reconcile after a disconnect. The journal and PostgreSQL notifications share the state transaction. Events have a unique key per attempt and event type. A failed event write rolls back the associated state change. IDs can have gaps. Health observations are sampled and a brief interruption may have no retained-lease event.

Delivery allows repeated computation with at most one committed result per task. A disconnected attempt can run concurrently with its replacement until local cancellation or timeout. There is no partial-record resume, process migration, lease extension, or guarantee for external side effects. Legacy object keys require immutable content between attempts. New managed jobs use the pinned manifest and verified input stream. Database availability, trusted workers and adequate storage remain prerequisites.

Stop older controllers before upgrading. Existing jobs, live leases, saved checkpoints and delayed retries stay in place. Event history starts at migration 011. Historical transitions are not reconstructed. There is no journal pruning policy yet.
