# 0024 · Validate receipts before publication and reconcile abandoned resources

Accepted 15 December 2026. Extends [ingestion](0007-dataset-ingestion.md), [execution consistency](0020-execution-consistency.md) and [worker power controls](0019-worker-power-policy.md).

## Publication

Both complete reports and final cumulative batches pass through the artifact writer against a discard sink before the outcome is stored. A CSV table or sorted run is checked alongside one previously accepted sibling, if present. The existing parent lock serializes header selection. The validation stream contains at most two bounded envelopes. This incurs extra CPU and, for external reductions, temporary disk I/O under the lock. The database deadline is checked again before commit. Failure rolls back the outcome and leaves the same lease usable until its normal deadline. Exact replay still returns the accepted outcome. Structural validity cannot prove accurate computation by an enrolled peer.

Artifact regeneration remains on demand. For earlier installations use `go run ./cmd/controller verify-results` with controller configuration against an up-to-date offline database or restored copy. The check uses read-only connections, pages through managed successes and logs job IDs on errors. It never starts listeners or changes rows. Check disk space and database availability first. If an old artifact remains invalid, retain the original receipt for audit, recover the original dataset if needed and resubmit the operation with a fresh idempotency key. Never update a receipt in place.

## Storage recovery

The controller enforces a 15-minute upload context. Each generated dataset UUID has a single upload writer. A PostgreSQL sweep at startup and every minute can claim up to eight non-ready rows older than twice that deadline. It locks and changes the state to deleting before contacting object storage, leaving a five-minute reclaim delay. Publication and reservation require staging state. The 45-second sweep aborts incomplete uploads and deletes the exact reserved keys. A failure preserves the reservations for retry. The operator listing reports unpublished bytes.

The database and object store do not share a transaction. Reconciliation assumes bounded object operations, a reliable database clock and exclusive GRID ownership of managed keys. An out-of-band writer, a write completing beyond the grace interval or loss of database metadata can still require manual reconciliation. Host upload temporary files are outside this sweep.

## Local execution and notifications

A worker takes an exclusive profile lock before sandbox probes, cleanup and participation. The controller cannot select local paths or Docker arguments. Reconciliation requires the same profile path, worker identity and local daemon. Legacy containers without the ownership label require manual review. The lock scopes one profile and does not impose aggregate limits across profiles. Workload inputs are still mounted individually and read-only.

Redis signals are coalesced per waiting generation. Only authenticated polls that find no work may wait, outside a transaction, for at most 1.5 seconds with a cap of 256 waiters per controller. Each wake triggers at most one fresh database claim. Lost or repeated signals confer no ownership. Database fencing and bounded retry rules are unchanged.
