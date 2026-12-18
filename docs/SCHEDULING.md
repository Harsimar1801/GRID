# Adaptive task scheduling

GRID uses deterministic placement policies with PostgreSQL as the authority for worker registrations, queue state, leases and attempt history. Redis remains a wakeup signal. The default policy is estimated completion time. Change the policy in the controller's environment and restart it. Existing leases remain in force.

| Setting | Default | Meaning |
| --- | --- | --- |
| GRID_SCHEDULER_STRATEGY | completion_time | Select round_robin, least_loaded, weighted or completion_time |
| GRID_SCHEDULER_FAIR_WAIT | 20s | An eligible worker continuously waiting this long takes precedence over policy scores |
| GRID_SCHEDULER_POLL_WINDOW | 5s | Consider only workers that polled within this interval |
| GRID_SCHEDULER_TELEMETRY_TTL | 90s | Block new work after this long without a resource report |
| GRID_SCHEDULER_WEIGHTS | 2,1,2,3,1,2,2 | Relative weights for CPU, RAM, queue headroom, throughput, benchmark, network and reliability. Each is 0–100 and at least one must be positive |

Scheduler durations accept 1s through 1h. A poll window shorter than the worker's two-second idle poll interval can reset its waiting age.

[Prototype 2 runtime scheduling](RUNTIME_SCHEDULING.md) uses the same policies and settings with additional admission checks and per-invocation service estimates. The formulas below describe dataset work.

## Elastic balancing

An opted-in worker joins the execution pool through its first compatible poll. The controller keeps nonbinding worker preferences for up to 32 pending partitions per job. A worker with no local preference can claim open work or steal one pending partition from another worker when the time savings cover the transfer and both thresholds. A worker that cannot accept new tasks releases its preferences to eligible pollers. Existing leases are preserved.

| Controller setting | Default | Meaning |
| --- | --- | --- |
| GRID_ELASTIC_ENABLED | true | Set to false for the original adaptive pull policy without preferences, stealing or pressure holds |
| GRID_OVERLOAD_CPU_PERCENT | 95 | Host CPU utilization that blocks new work, 1–100 |
| GRID_REBALANCE_MIN_GAIN | 250ms | Minimum predicted time saved after transfer, 1ms–1h |
| GRID_REBALANCE_MIN_PERCENT | 15 | Minimum saving as a percentage of that partition's service time on the donor, 1–100 |
| GRID_REBALANCE_COOLDOWN | 5s | Minimum interval between steals for the same job and worker pair, also the pressure hold after an overload reading, 1s–1h |

Use identical settings on all controllers. Lower thresholds allow more small steals and increase scheduling traffic. The cooldown applies in both directions and survives reconnects. See [ADR 0018](adr/0018-elastic-balancing.md) for the cost calculation, ownership guarantees and static comparison.

The fleet decision also checks overdue workers before honoring queue-head preferences. When a poller yields the head to an overdue peer, it may still claim a later task already routed to itself in the same window. A fair handoff must respect the pair cooldown. It must preserve or reduce the donor tail, with a small allowance for forecast noise only when transfer cost does not increase. That allowance is the smaller of 5% of donor service time and the configured minimum gain. The decision records the handoff as `fair` and starts a cooldown. Ordinary steals retain both minimum gain thresholds. Decisions distinguish the scored population from the eligible idle population. No wait bound is promised for incompatible, cooling or substantially more costly placements.

## Admission and queue order

The [job ETA engine](adr/0017-job-eta.md) independently simulates the queue for operator forecasts. Scheduler decision times describe a placement at claim time. The [ETA API](CONTROLLER_API.md#job-eta) updates as work proceeds.

The queue first locks the highest-priority eligible job, with creation time and job UUID breaking ties. Ready tasks are ordered by attempt count and UUID. Elastic placement can choose within the first 32 pending tasks and examine up to eight jobs when a placement is declined. The scheduler compares recent authenticated pollers with [ONLINE health](adr/0014-worker-health.md) and compatible dataset capabilities. New workers advertise whether execution is enabled. Legacy clients that omit this flag remain compatible when they poll. A worker must have a free execution slot, sufficient registered contribution, at least 64 MiB of effective available RAM and at least 0.10 CPU-equivalent of estimated host headroom. The 0.10 threshold is the minimum to admit a throttled task. Docker still caps it at one CPU-equivalent. GRID uses one slot per worker. A busy or exhausted worker cannot qualify through a high score.

Free CPU is the smaller of the contribution ceiling and logical cores times the measured idle fraction. Free RAM is the smaller of registered contribution, telemetry contribution and measured free RAM. Missing individual metrics and workers inside the initial telemetry grace period use registered limits as provisional estimates. Expired profiles exclude the worker until refreshed. A fresh zero remains a zero. Telemetry changes between samples and cannot reserve resources outside GRID.

On a losing poll the controller commits poll interest and returns an empty claim. Only the winning worker's own authenticated poll can create a lease. A recent winner that stops polling ages out of contention. Renewing registration clears poll interest, waiting age and telemetry from the prior session. The worker keeps its recorded attempt history and last assignment. Parent-job locking, worker-row locking and existing one-live-attempt indexes prevent concurrent claims from handing the same task to multiple workers. The queue reserves no work for idle workers and retains the existing one-slot cap.

## Formulas

Let `B` be estimated input bytes, `R` execution throughput, `N` transfer throughput, `p` reliability and `L` the session’s smoothed worker RPC round trip in seconds. With CPU headroom H clamped to 0.1–1, the shared transfer and compute estimates are `B/N + 2L` and `0.25 + B/(R H)` seconds. Expected task time `T` is their sum divided by `max(0.25, p)`. A successful S3 size lookup at submit provides the size hint. The total lookup budget is 750 ms. Missing sizes use 16 MiB.

Workers time acknowledged heartbeat and telemetry frames with a monotonic clock and send the previous sample on the next heartbeat. The first valid sample seeds L. Later observations use `0.75 × L + 0.25 × sample`. Zero means unknown and samples above five seconds are ignored. A new registration clears L. Without a sample the model uses the original bandwidth-only estimate. This application-level timing includes controller processing. The two round trips approximate input request and publication overhead. They do not model every RPC, jitter, or contention.

The last 32 closed attempts per worker supply history. Reliability is `(4 + successes) / (5 + observed outcomes)`. Observed outcomes include success, expiry and reported failures. Cancelled and aborted attempts do not count. Transfer throughput uses completed input-stream bytes divided by stream time. Execution throughput uses successful attempts' bytes divided by elapsed start-to-finish time minus the measured transfer. Rates use a 10 ms denominator floor, omit samples below 64 KiB and are clamped to 0.125–4096 MiB/s for scoring. Execution uses benchmark divided by four when history is missing. Benchmark and transfer defaults are 200 and 32 MiB/s. These are operational priors. The benchmark measures SHA-256 and history includes container startup and reporting. A controller-side stream measurement includes both storage and worker transport overhead.

| Policy | Rule |
| --- | --- |
| Round Robin | Choose the eligible worker with the oldest committed assignment. A worker with no assignments goes first |
| Least Loaded | Maximize the mean of fractional CPU headroom, RAM headroom and free queue capacity |
| Weighted Resource-Aware | Maximize the weighted mean of the seven normalized features |
| Estimated Completion Time | Minimize the projected job completion time |

Headroom features are capped to [0,1]. Throughput, benchmark and network normalize as `rate/(rate+reference)`, with references 50, 200 and 32 MiB/s. For network scoring the effective rate is `S/(S/N + 2L)` where S is the larger of 64 KiB and estimated transfer bytes. Reliability is already a fraction. The score for completion time is `1/(1 + projected seconds)` and the Round Robin score is zero.

For completion time let `S` be the number of other ready tasks. Calculate `r_i` as worker i's inverse task time using the mean input size of those siblings. Let `F` be the total sibling service rate from idle eligible workers. For candidate i estimate `(S + T_i * r_i)/F` seconds to drain the ready backlog. The added capacity reflects the candidate's time spent on the selected task. Projected job completion is the maximum of this drain estimate, `T_i` and the longest remaining lease for active siblings. Remaining lease time is a conservative proxy. When job estimates tie, the completion policy prefers shorter task time. Remaining ties use oldest assignment and stable worker ID.

For open work and retries, an eligible worker past the fairness threshold wins over scores. The longest continuous wait takes precedence within that group. A committed assignment clears the waiting age. Resource limits, compatibility, existing queue preferences and the cost and cooldown rules for stealing take precedence over waiting age.

## Inspection and complexity

The operator task endpoints expose `scheduling_decision` for the most recent adaptive attempt. It contains the strategy, winner, eligible count, fairness override, resource values, estimated input bytes, optional `round_trip_seconds`, normalized feature vector, score and projected times. PostgreSQL retains the receipt on each attempt. Receipts contain no credentials or lease secret. Losing polls make no placement record.

The scorer uses O(W) time and memory for W workers in ID order, with O(W log W) time for unsorted callers. The database reads recent pollers via the poll index, their active tasks and at most 32 closed attempts each via the history index, along with the selected job's tasks. The placement scan runs inside the claim transaction with no network I/O. S3 size lookups run before submission.

The estimate is a greedy snapshot across current pollers. It approximates ready siblings by mean size and excludes delayed retries and future arrivals. The worker with the earliest task estimate can still make a poor assignment for the overall job if task sizes are uneven or worker availability changes. The synthetic benchmark varies input size and worker rates. Compare estimated policies on a representative cluster before interpreting the trace as a throughput forecast.

Run `go test -run '^$' -bench . -benchmem -benchtime=1s ./internal/scheduler` for comparative placement cost and a deterministic synthetic job trace. The simulation uses the same service-time estimates as the scheduler. It excludes lease polling, SQL, actual network transfers and Docker.
