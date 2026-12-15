# 0020 · Fenced execution and idempotent submission

Accepted 2026-12-14. Supersedes the session replacement, report proof and submission rules in [0009](0009-task-queue.md) and [0015](0015-distributed-recovery.md). Extends [0016](0016-batch-checkpoints.md).

## Guarantee and assumptions

GRID permits overlapping and repeated computation. A committed claim consumes one attempt even if the worker never receives the response. Bounded retries, cancellation or lack of capacity can leave a partition without a successful result. **At most one successful partition result can commit per task.** There is no exactly-once execution guarantee.

All controllers must share one authoritative PostgreSQL history, with durable commits, intact constraints and a trustworthy database clock. The design assumes trusted administrators, in-process store callers, authenticated workers, immutable inputs and protected credentials. A worker with valid authority can still compute an incorrect answer. Neither hashing nor fencing verifies the calculation. External effects, independent writable database primaries, clock rollback and restoring stale database backups are outside this guarantee. Fence old controllers and workers before restoring a backup. Redis, scheduler preferences, health events and ETA observations never confer ownership.

## Assignment and authorization

1. A worker advertises `supports_fencing` and presents its current registration. A claim locks the approved certificate record and registration before the job and task. Competing schedulers can skip busy parents. A unique index enforces one active task per worker, another enforces one open attempt per task.
2. Increment the task's existing attempt count by exactly one, allocate an attempt UUID and an independent private lease UUID, set a database deadline and persist the owner session. These writes, placement and checkpoint selection share one transaction. The immutable attempt ordinal is the fencing token. It increases from 1 through the configured budget, at most 10, **within one task**. A rolled-back claim exposes no token. An empty poll grants no rights.
3. Every Report and FetchInput carries task ID, lease ID, attempt ID and fencing token. The controller verifies the certificate, worker ID, current registration, immutable attempt tuple and ownership. Input reads require a running task. The controller rechecks before each chunk. Bytes already sent cannot be recalled.
4. Report locks the registration before the parent, then rereads the task and attempt after acquiring the parent lock. It compares state, owner, lease, attempt, ordinal and deadline. A repeated start checks ownership without renewal. Any new publication rechecks database time after tentative writes and before commit. A lock stall during reduction or result insertion can therefore roll back a report. The authorization point is the final check under transaction locks. Commit visibility and acknowledgment can occur later. Revocation and registration rotation serialize with these locks.
5. Transport reconnect with the same active registration can continue an unexpired assignment. A new registration, explicit departure or credential replacement fences the previous session, including its input reads and receipt replays. Even a replacement with the same worker ID cannot adopt that assignment. The ordinary agent re-registers on reconnect. Its old slot stays reserved until expiry or cancellation. Health suspicion alone never revokes or extends a lease.

## Commit, replay and recovery

| Boundary | Outcome |
| --- | --- |
| Before the claim commits | Rollback leaves the task eligible and the attempt count unchanged. |
| Claim committed, response lost | The lease occupies the slot until normal expiry. Repeated polls cannot issue a competing lease. |
| Nonfinal batch | The manifest, bytes, checksums, attempt cursor and trimming commit together. An identical current batch is safe to repeat. Skipped, conflicting or older batches cannot advance progress. |
| Missing or damaged acknowledged prefix | The active attempt cannot silently switch prefixes. A fresh claim can restore the newest compatible verified generation or restart the affected partition. |
| Whole-partition checkpoint | This is a successful immutable receipt. Recovery or a matching final report can promote it without another execution. |
| Direct final report | Task result, attempt outcome, structured checksum when applicable, job rollup and any recovery event share one transaction. A unique index covers scalar and structured successes. A deferred check rejects a result without its matching successful attempt. |
| Controller dies around COMMIT | PostgreSQL either rolls back or retains the whole transaction. A lost response leaves the caller uncertain. Reconcile against task state or repeat the identical report with the same valid registration. |
| Expiry versus report, recovery or cancellation | Parent locking orders writers. Expiry matches the current open tuple and database deadline. Committed siblings survive. Only retryable unfinished partitions with remaining budget can return to the queue. |

An attempt UUID identifies its single terminal outcome. The authenticated proof and exact stored outcome bind a replay. Retryability, classification and payload must agree. An identical closed outcome can be acknowledged after its deadline without writing another result. A final batch uses its recorded digest even after progress pruning. A damaged structured receipt blocks acknowledgment. Partial batches additionally use their version, ordinal and output digest. No worker can overwrite an accepted result by replaying an earlier attempt.

## Submission keys

Optional cluster-wide keys on both job APIs identify a logical submission. A unique SHA-256 key hash reserves a job UUID with a deferred foreign key, in the job and task transaction. A concurrent insert waits for the first transaction. At PostgreSQL READ COMMITTED isolation a subsequent statement sees the winning digest and UUID. Aborting the first submission releases the reservation. A different digest conflicts. Matching replays can repeat planning and wakeups but return the same job ID.

The digest covers the effective retry policy and priority, plus ordered legacy keys and adapter, or normalized managed configuration and the pinned manifest with effective planning options. Advisory legacy size probes are excluded. Managed HTTP requests still require a readable, valid source for planning. After source deletion use the job ID. Omitting a key creates a new job per request. Keys persist with their jobs. There is no time-based eviction or per-tenant scope.

## Deployment and verification

Drain workers and finish active attempts before upgrading. Stop old controllers, apply migration 016, start updated controllers, then update and reconnect workers. Older workers cannot claim. Existing attempts lack a provable session. Unfinished pre-upgrade leases retain their original expiry and consume their existing attempt budget. They can only expire or be cancelled. Existing committed results and valid saved checkpoints remain recoverable.

Tests use isolated schemas. Two independent controller instances share one PostgreSQL history. A child process is killed while a database trigger blocks after writing the attempt outcome. The test verifies rollback before allowing expiry, restart, reassignment and final replay. Other tests cover races with expiry, overlapping owners, repeated messages, retired sessions, altered proofs, checkpoint damage and simultaneous submissions. These tests do not simulate database failover or physical multi-host partitions.
