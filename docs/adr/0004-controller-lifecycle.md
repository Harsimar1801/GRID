# 0004 · Controller lifecycle and durable membership

Accepted 2026-12-14. Updates the worker locking decision in [0001](0001-authoritative-execution.md) and extends the HTTP surface described in [0003](0003-local-stack.md).

> See [ADR 0020](0020-execution-consistency.md) for current submission, session fencing, checkpoint and replay rules. Registration replacement blocks further writes from the old session.

## Registry and consent

One PostgreSQL schema owns one cluster. Migration 002 creates its permanent UUID once. Every job belongs to that schema. The workers table records each worker ID's latest explicit registration, declared limits, last claim poll and voluntary departure. Registration requires an opted-in client, and the shared development credential still assumes honest peers.

A new registration rotates the session UUID in one upsert. A claim updates the matching active row and checks both declared limits before taking the job lock. This replaces the advisory lock on worker IDs. Concurrent polls, replacement and departure serialize on that row. A delayed unregister cannot remove the successor. The partial unique index still enforces one running lease per worker ID.

Registration gates new work. A lease independently authorizes its existing report until expiry, cancellation or resolution. This keeps valid work recoverable during an upgrade or a worker restart. Migration 002 creates inactive records for legacy in-flight workers with unknown limits. Existing lease IDs remain usable. Older agents must upgrade to register before claiming more work.

A crash can leave a worker registered. Treat last_seen as a poll timestamp. Online status, session expiry, authenticated node identity and heartbeat policy require additional design.

## Transactions and cancellation

One statement records registration or departure. One transaction creates a job and all tasks. One claim transaction locks the worker, then the job, then updates a task. Reports, recovery and cancellation lock the job before tasks. No operation locks the worker after locking a job. Cancellation moves all outstanding tasks and the parent to cancelled atomically, clearing leases and leaving successful partition checkpoints intact. Repeating cancellation succeeds. A completed or failed job cannot be cancelled. A worker may finish local computation after cancellation. Its report will be rejected.

## Service lifetime

The controller verifies migrations and the registry and acquires both loopback listeners before serving. Readiness checks the registry on each request. Redis remains optional. SIGINT, SIGTERM or a listener failure removes readiness, stops the recovery loop and drains both transports concurrently. A configurable deadline forces outstanding connections closed. The engine waits for serving and recovery goroutines before releasing the database pool. Startup never clears jobs, sessions or leases.

HTTP operator routes use the same bearer token and submit/cancel implementations as gRPC. The original read-only console projection remains separate. Session and lease IDs never appear in the operator projection. This decision introduces no placement policy.
