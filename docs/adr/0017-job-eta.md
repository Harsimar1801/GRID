# 0017 · Dynamic job completion estimates

Accepted 2026-12-14. Extends [adaptive placement](0011-adaptive-scheduling.md), [recovery](0015-distributed-recovery.md) and [batch checkpoints](0016-batch-checkpoints.md).

## Decision

Simulate outstanding work from a repeatable-read PostgreSQL snapshot using the database clock. The forecasting package has no storage or scheduler side effects. A forecast can never release a lease, reserve a slot, trigger recovery or commit a result. The [operator API](../CONTROLLER_API.md#job-eta) calculates a fresh forecast on request.

Migration 013 subscribes active and newly submitted jobs to a controller sampler. It runs at startup and every two seconds with a five-second context deadline. Each sample reads current workers, assignments, retry times, input sizes, checkpoints, and performance history. A join becomes capacity after a compatible poll. Changed throughput, transfers, checkpoint publication or restoration, failure, redistribution, overload and departure appear on the next snapshot. Short transitions between ticks can be missed. The recovery journal remains the event record.

A transaction-scoped advisory lock prevents simultaneous sample writers in the same schema. The sampler retries a serialization conflict once with a fresh snapshot. Each job retains the newest 360 observations, about 12 minutes at steady cadence. The terminal sample and subscription removal commit together, so a restart can finish the observation. Completed jobs from before migration have no historical backfill. Current reads create no history entries. No dataset, lease or credential data is stored in forecast JSON.

## Timing model

Apply an exponential moving average to positive finite samples, oldest first. Initialize at the first observation, then use `mean = 0.7 × previous + 0.3 × observation`. Track variation with the same update using `abs(observation − previous) / max(observation, previous)`. The window covers the latest 32 successful attempts per worker. Execution rates and durations are specific to the operation kind. Network rates are shared across operations on the same worker.

- Compute duration runs from start acknowledgment (or lease grant if absent) to completion, less measured input transfer. Learn bytes per second and seconds per batch. A restored attempt contributes only bytes and batches processed after its restored prefix. A live verified checkpoint contributes one cumulative observation from this attempt. Each refresh recomputes from history, preventing repeated sampling of one prefix from overwhelming the average.
- Compute time is `0.35 × seconds_per_batch × remaining_batches + 0.65 × remaining_bytes / rate`. The duration term accounts for repeated sandbox startup. If only duration is known, use it alone. The cold fallback is 0.25 seconds per batch plus bytes divided by one quarter of benchmark throughput, defaulting to 50 MiB/s. Unknown input sizes use 16 MiB provisionally.
- Divide compute time by available CPU equivalents clamped to 0.1–1. Add full input bytes divided by measured network rate (default 32 MiB/s) until transfer finishes. For active work, subtract time already spent since start or the latest checkpoint, excluding a completed transfer. Retain a 10% residual floor on overruns and lower confidence.
- Reuse the recovery engine's checksum and compatibility checks. Only a verified prefix reduces remaining work. A queued restore adds the measured average checkpoint lookup and validation time, initially 50 ms. Recovery still transfers the full partition. A live attempt already paid its restore cost.
- Managed jobs include one projected on-demand aggregation or packaging pass after the last partition. Use the same rate and duration blend over bytes and partition count, by operation kind. The first successful global result or artifact build per job supplies a timing, with the latest 128 jobs considered. The fallback is 5 ms per partition plus total input bytes at 32 MiB/s. Client download time is excluded. Job success means partition commit, so a terminal success returns zero remaining time. Compare `execution_seconds` to job completion and the combined forecast to completion plus one immediate result build.

## Queue simulation

Pin active work to its owner. Model BUSY slots becoming available after their assignments, even when a long-running task has aged out of the idle polling window. Respect the registered and configured contribution limits, health, current poll interest, CPU and RAM thresholds, managed operation support and checkpoint version. The simulator handles multiple slots. Current PostgreSQL ownership and worker execution enforce one slot per machine.

A suspected or offline owner, or an expired lease, puts unfinished work back in the forecast after outstanding lease time, a one-second expected sweep wait and bounded exponential backoff. Existing retry deadlines take precedence for already requeued work. A sealed whole-partition result needs only a sweep. Exhausted retries on a lost assignment suppress the ETA. A live owner may reconnect before expiry, so this forecast is conditional.

Schedule ready tasks by priority, job age, job UUID, attempt count and task UUID. Use the earliest finishing compatible free slot, breaking ties by worker ID. Advance the simulated clock to the next release or free slot when needed. One heap per capability class keeps delayed work from blocking ready jobs. Forecast the last finish for each job. This approximates the actual pull scheduler. Fairness overrides, polling latency, future submissions, further failures and future resource changes can alter the order.

For T tasks, J jobs and S slots, queue simulation takes O(T log T + (T + J) × S) time with a fixed number of capability classes and one production slot per worker. Memory is linear in tasks, jobs, slots and the bounded history per worker. Database cost also includes reading the active queue and validating up to three retained generations per active or retrying batched task. Large clusters should measure sampler cost before reducing the interval.

## Confidence and evaluation

Use the least sampled assigned worker/operation pair. The range is `floor(total × (1 − spread))` through `ceil(total / (1 − spread))` seconds, with an upper minimum of one second for unfinished work. These are planning ranges with no statistical coverage guarantee.

| Confidence | Conditions in precedence order | Spread |
| --- | --- | ---: |
| unavailable | No compatible capacity, retry budget at risk, cancelled or failed | No range |
| low | Fewer than 3 observations | 0.85 |
| low | Unknown input size, recovery, saturation, timing overrun, uncertain queue delay, dominant unmeasured transfer or variation above 0.35 | 0.70 |
| medium | Fewer than 8 observations, variation above 0.15 or fewer than 3 managed aggregation samples | 0.40 |
| high | Remaining stable forecasts | 0.20 |

Low confidence returns a range without a point estimate. Completion returns zero. Test fixed traces with `go test -v ./internal/eta`. With the [local test fixtures](../../README.md#verification) and pinned sandbox image, `go test -count=1 -v ./cmd/controller -run TestETADockerComparison` compares the first measured execution prediction against the remaining database-clock job duration. See [project state](../PROJECT_STATE.md) for observed results and limitations.
