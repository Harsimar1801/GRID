# 0009 · Persistent task queue and delivery guarantees

Accepted 2026-12-14. Extends [authoritative execution](0001-authoritative-execution.md) and [controller lifecycle](0004-controller-lifecycle.md). Supersedes their task state labels, immediate retry behavior and duplicate report handling.

> See [ADR 0020](0020-execution-consistency.md) for current submission, session fencing, checkpoint and replay rules. Registration replacement blocks further writes from the old session.

## Ownership

PostgreSQL owns jobs, tasks, attempt receipts, deadlines and results. A worker polls with its approved certificate and current registration session. Inside one transaction the controller locks the credential, updates the registration row, checks for an occupied slot, locks an eligible parent job using FOR UPDATE SKIP LOCKED, then locks and updates one task and inserts its attempt. A committed claim returns a public attempt UUID and a separate private lease UUID. A unique index limits each worker to one leased or running task. Another unique index permits only one open attempt per task.

The database clock decides when a lease expires. The report transaction locks the parent before reading the attempt receipt. Its conditional task update checks the lease and deadline at the point of mutation. Recovery uses the complementary deadline test under the same parent lock. The authenticated worker ID must match the attempt owner. Re-registration replaces the session for new claims. Existing leases remain bound to the worker identity and lease secret. A revoked credential loses access immediately after serialized revocation. Heartbeats do not extend leases.

## State and delivery

| Task state | Meaning and next action |
| --- | --- |
| pending | Newly submitted task awaiting its first claim |
| leased | Attempt created and deadline assigned. The worker can acknowledge start or report directly |
| running | Worker acknowledged execution. Repeated starts under a live lease succeed without extending it |
| checkpointed | The complete partition result is durable and ownership has ended. Recovery finalizes it without re-execution |
| completed | Immutable committed result |
| retrying | Ownership released, waiting until retry_at before a new claim |
| failed | Permanent failure, exhausted attempts or fail-fast sibling termination |
| cancelled | Operator cancelled the task or job. Late results are fenced |

Delivery uses **bounded at-least-once attempts**. An unanswered claim can consume an attempt even if the worker never begins computation. Losing a connection or expiring a lease may cause repeated computation, including overlap with a disconnected worker. PostgreSQL accepts at most one committed result per task. Worker-side external effects have no exactly-once guarantee. Job submission creates a new job per request.

A final lines report stores the checkpoint and completes the task in one transaction. A checkpoint_lines report persists the same full result and leaves finalization to the next sweep or a matching final report. The progress view counts each stored result once, including a checkpoint awaiting finalization. A matching replay of a recorded success or reported failure returns success, even after restart or reassignment. Changed results, different failures, expired attempts and cancelled leases are rejected. Cancellation repeats are safe. A single task cancellation leaves siblings eligible and the parent closes as cancelled once all siblings finish. A permanent failure or exhausted retry budget fails the parent and fences unfinished siblings. Committed checkpoints survive both paths.

## Ordering, retries and recovery

Priority is inherited from the job. Higher numbers win among eligible unlocked jobs, then earlier creation time and UUID. Within a job, fewer attempts and task UUID break ties. Concurrent polls can bypass locked jobs. Sustained higher priority traffic may starve lower priorities. An empty claim is a signal to poll again.

A retryable report or an expired lease schedules another attempt when the budget allows. Delay is the smaller of one hour and retry_seconds multiplied by two to the power of the failed attempt ordinal minus one. The retry timestamp is durable. Polls check eligibility directly. Redis publishes best-effort wakeups only. A missing, premature or duplicate notification cannot grant a lease.

The controller runs recovery at startup and every two seconds, up to 64 tasks per sweep. It preserves unexpired leases and finalizes saved checkpoints. Expired attempts consume their original budget. Cancellation fences database writes but cannot interrupt an offline process. Operators should allow for sweep backlog, retry delay and polling latency.

## Upgrade

Stop older controllers before migration 006. It changes the task state type and replaces task indexes and guards. Existing queued and successful tasks become pending and completed. Live leases retain their owner, secret and deadline and receive an attempt ID. Earlier closed attempts retain their counts and committed results. Historical receipt details unavailable under the old schema cannot be reconstructed. The migration rewrites the task state column and requires an exclusive table lock.
