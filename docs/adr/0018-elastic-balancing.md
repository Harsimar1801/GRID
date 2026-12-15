# 0018 · Elastic balancing of pending partitions

Accepted 2026-12-14. Extends [adaptive placement](0011-adaptive-scheduling.md), [worker health](0014-worker-health.md), [recovery](0015-distributed-recovery.md) and [job forecasts](0017-job-eta.md).

## Decision

Scale with the private cluster's opted-in CPU capacity. A newly registered worker participates on its first authenticated execution poll. The controller never starts a machine or changes a contribution limit. Retain one real slot per worker and a shared PostgreSQL queue. Use controller-side work stealing so workers never exchange data, commands or credentials directly.

Migration 014 adds a bounded set of worker preferences for pending tasks, a cooldown per job and unordered worker pair, and worker pressure observations. A preference grants no lease, attempt, right to fetch input or authority to submit results. It carries no data. Existing pending jobs acquire preferences on their next successful adaptive claim. A worker that never polls contributes no new capacity.

## Claim and redistribution

1. Validate the credential and session, lock the polling worker and pick the highest-priority compatible unlocked job. The controller can examine up to eight jobs per poll. If placement is declined, a savepoint releases the skipped parent lock so the next eligible job can use the slot.
2. Consider up to 32 pending tasks in stable UUID order. A worker takes its first valid local preference. Without one, the normal [placement policy](../SCHEDULING.md) selects the winner for the first unplanned or released task. Release preferences when an idle worker stops polling, leaves, drains, becomes overloaded, loses compatibility or fails the health checks. Releases can proceed during a pair cooldown because the preferred destination cannot accept work. A healthy busy worker keeps existing preferences and can donate them. It cannot accept a second lease.
3. When all tasks in the window have viable preferences elsewhere, an idle caller can steal **one pending task**. Demand both the absolute and relative savings below. On a successful claim, fill only empty preferences for remaining tasks by minimizing projected worker finish time, breaking ties by worker ID. An existing preference cannot bounce between workers. A successful steal prevents further steals in either direction for that pair and job during the cooldown. Other workers can still help.
4. Persist preference additions, cooldown, attempt, scheduling decision and lease under the same job lock and transaction. Recheck job membership and ready state on the lease update. A failed attempt insert rolls back all changes. The database removes preferences when a task exits pending and removes cooldown rows at job termination. Termination and recovery continue to serialize on the parent. Ready retries retain their existing order, attempt budget, checkpoint validation and compatibility gates.
5. After a committed steal, release or retry assignment, request a fresh ETA sample. Coalesce requests over 250 ms. The periodic two-second estimate and fresh operator reads still work after controller restart or a lost local signal. The forecaster sees committed assignments and pressure. It approximates future placement and does not replay every preference or cooldown.

## Transfer and overload policy

For input bytes B, measured processing rate R, network rate N, CPU headroom H and reliability P, the balancing estimate in seconds is

`service = (0.25 + B / (R × clamp(H, 0.1, 1)) + B / N) / max(0.25, P)`.

Use the scheduler's bounded rates and cold defaults. Remove restored bytes from measured compute throughput. Every destination pays for the whole input. No output or live container is copied.

Let D be the donor's modeled remaining busy time plus the service cost of its pending preferences in the window. Busy time is the attempt's original service estimate less elapsed time, capped by remaining lease time with a 50 ms floor. For candidate cost A on the donor and B′ on the idle caller, compute `after = max(D − A, B′)` and `gain = D − after`. Choose the largest positive gain clearing both minimum seconds and minimum percentage of A. This estimates improvement for the two workers. A third worker may still determine job completion.

A fresh CPU utilization at or above the threshold, less than 0.10 free CPU-equivalent, less than 64 MiB available RAM or insufficient contribution limits blocks new assignments. The pressure hold persists through a new session, and each high reading extends it. When the hold expires, a fresh high reading still excludes the worker. Expired telemetry follows the separate health policy. Pressure does not imply a failed heartbeat or expired lease.

## Boundaries and cost

Running, leased and checkpointed tasks stay in place. Prototype 1 supports checkpoint restoration during recovery. It has no cooperative pause and handoff protocol for voluntary live migration. A lost worker retains ownership until the normal lease fence permits recovery. No retry budget is spent on pending work redistribution.

Claim and recovery queries use `FOR NO KEY UPDATE SKIP LOCKED` on the parent job. This serializes competing execution changes while allowing the foreign key reference taken by an ETA history insert. A paused sampler cannot cause a ready job to be skipped solely because of this reference. Job IDs stay immutable. A regression test holds the history transaction open throughout both a claim and a recovery observation.

For W workers and K ≤ 32 pending entries, planning takes O(K × W) time and O(K + W) working memory per job in addition to existing PostgreSQL queries and the base scorer. The window bounds balancing work, not the existing per-job statistics query. Polling delay, stale resource observations, unknown input size and the eight-job search bound can leave capacity idle. Keep controller balancing settings consistent across replicas.

## Comparative benchmark

Run `go test ./internal/scheduler -run '^$' -bench BenchmarkElasticScaling -benchmem -benchtime=300ms`. Both traces start with 24 identical 32 MiB pending partitions assigned to a worker processing 8 MiB/s. A 32 MiB/s worker joins at 10 s. Both links run at 64 MiB/s. The static trace keeps all original assignments. The elastic trace uses the same planner with two-second idle polls, the default five-second cooldown and one slot each.

On the local Windows i5-12450HX, simulated makespan was 114.0 s static and 66.5 s elastic with ten steals, a 41.7% reduction on this trace. Simulation CPU cost was 34.6 µs versus 61.4 µs per job. The trace excludes SQL, real network traffic and container startup variation. The controller's disabled mode uses the earlier adaptive pull policy, which can also use new workers. The fixed-assignment baseline specifically measures the effect of moving already planned pending work.
