# 0016 · Application-level batch checkpoints

Accepted 2026-12-14. Extends [partition recovery](0015-distributed-recovery.md) and [result receipts](0013-result-aggregation.md).

> See [ADR 0020](0020-execution-consistency.md) for current submission, session fencing, checkpoint and replay rules. Registration replacement blocks further writes from the old session.

## Decision and scope

Persist a complete, verified prefix of a single partition in PostgreSQL, remote from the executing worker. Migration 012 keeps the partial bytes, manifest, progress and SHA-256 together so one database transaction publishes all of them. The existing 448 KiB partition envelope limit makes this practical. Large immutable inputs stay in object storage. Workers need no database or bucket credentials. Machine memory, open files and container state have no role in restoration.

Managed CSV, JSON Lines and text operations use a record interval pinned at submission. The planner records exclusive byte offsets at logical record boundaries, including quoted multiline CSV fields. Each batch receives the original CSV header. The controller counts header bytes once. A partition has at most 64 batches. An image, legacy line-counter task, disabled interval or partition fitting in a single batch uses whole-partition recovery. Completed siblings keep their receipts in every case.

## Publication and recovery

1. A worker advertises checkpoint version 1 when it supports the predefined image. A job with any multi-batch partition requires that capability in both claim and worker selection. A replacement obtains a fresh lease under the normal retry budget. No worker can select a resume offset.
2. During claim, the controller checks up to three retained generations in descending publication order. Each manifest binds the task, originating attempt, partition ID, input SHA-256, normalized operation digest, version, batch ordinal, logical count, byte offset, last batch digest and cumulative output size, count and digest. Check the manifest SHA-256, indexed columns, planned boundary, output bytes and envelope metrics before use. Each generation stands alone.
3. Missing, stale, corrupt or incompatible generations are skipped. With no valid generation the worker begins at record zero of that partition. A database read failure rolls back the claim. Changes that invalidate the serialized state or reducer semantics require a new checkpoint version. Checksums detect accidental damage. Participants and database administrators remain trusted.
4. The controller streams the whole pinned partition and verifies its hash. The agent waits for successful end of stream, checks size and stages only remaining batches from a local temporary file, sequentially in fresh restricted containers. It waits for the previous publication acknowledgment before starting the next batch. Local files are disposable.
5. The authenticated report identifies the lease and next one-based ordinal. Holding the parent lock, check the running attempt, owner, lease, expiry, version, operation, input length and record count. Merge with the latest valid cumulative result. Append independent rows in order, merge sorted runs stably and use the typed reducers for statistics, counts and exact sums. Recheck database time at publication. An identical current batch replay from its live attempt is safe. A skipped, conflicting or superseded report cannot advance progress.
6. A nonfinal report inserts one generation and trims older rows in the same transaction. The task remains running. Partial outputs never enter job aggregation. The last batch uses the existing lease-fenced partition commit with the result receipt, attempt digest and job rollup in one transaction. A lost final acknowledgment can be replayed after cleanup. A failed commit leaves the previous prefix available to automatic recovery.

## Recovery point and retention

With durable PostgreSQL and a valid latest generation, the target is at most **one batch of repeated computation per interrupted partition**, up to `checkpoint_records` logical records. There is no elapsed-time bound on an individual record. Loss of generations can increase replay up to the entire affected partition. A retry still needs the original input, budget and a healthy compatible worker. Recovery time includes outstanding lease time, the two-second sweep cadence, retry backoff, worker polling, input transfer and container startup. Existing terminal failure and cancellation rules apply.

Keep the newest three generations for unfinished tasks, including tasks waiting indefinitely for capacity. On startup and every minute the controller removes up to 512 generations for completed, cancelled or failed tasks whose last update is older than `GRID_CHECKPOINT_RETENTION` (default 24h, range 1m–720h). Cleanup leaves final receipts intact. The retained payload limit is 3 × 448 KiB per task plus manifests, database indexes, row overhead, dead tuples and WAL. Plan PostgreSQL capacity separately from the dataset quota.

## Cost and tuning

Each extra batch adds a sandbox launch, an authenticated report and a database transaction. Restaging reads the full input once per attempt. Merging, hashing and revalidating cumulative outputs costs work proportional to the sum of prefix sizes. For fixed-size batches with growing row output, cumulative writes can grow quadratically in batch count. Constant-size reductions cost less. The existing execution deadline and lease cover the whole attempt. Publication does not extend them. Increase the interval or lower the partition size if container startup dominates.

Local Windows sample on an Intel Core i5-12450HX, using `go test ./internal/checkpoint -run Checkpoint -bench BenchmarkCheckpoint -benchtime=200ms -benchmem`. One iteration combines 1,000 precomputed JSON Lines extraction results in batches. It includes the final merge and nonfinal checkpoint encoding, hashing, decoding and verification. Bytes count the logical partial outputs, manifests and digests. The sample excludes input execution, Docker, gRPC, database I/O and WAL.

| Records per batch | Nonfinal saves | Time per partition | Logical checkpoint bytes written |
| ---: | ---: | ---: | ---: |
| 500 | 1 | 1.92 ms | 10,914 |
| 100 | 9 | 7.58 ms | 98,120 |
| 50 | 19 | 14.73 ms | 207,149 |

## Upgrade

Apply migration 012 with the updated controller. Upgrade all controllers before submitting batched jobs. Existing manifests remain unchanged. Upgrade workers before enabling batched jobs or submit with `checkpoint_records: 0` while upgrading. See [job configuration](../WORKLOADS.md) and [verified progress](../CONTROLLER_API.md#batch-progress).
