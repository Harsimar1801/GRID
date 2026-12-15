# 0019 · Worker power policy

Accepted 2026-12-14. Extends [worker health](0014-worker-health.md) and [batch checkpoints](0016-batch-checkpoints.md).

The opted-in worker evaluates its power settings locally against the existing optional battery percentage and charging fields. With a policy enabled, it checks at startup and at most every ten seconds between samples, subject to sampler and network delay. The worker starts eligible polling after the controller acknowledges its first ready observation. A restrictive observation blocks further local claims immediately.

Migration 015 uses the authenticated telemetry state in the existing worker health view. Power restrictions and user pauses surface as DRAINING with reasons `power_policy` or `participation_paused`. Heartbeat failure and operator drain keep their existing precedence. Claim admission, elastic placement and ETA consume the same view. A fresh ready sample restores eligibility when the worker polls. Legacy telemetry omits the power state.

- At the drain threshold or a user pause, a batched task with a retry available finishes and publishes its current nonfinal batch before yielding. A final batch completes the task. A partition without batch checkpoints and a task on its last attempt may finish during graceful drain.
- At the hard minimum or when charging-only mode loses confirmed charging, the agent cancels its current execution context. A previously acknowledged checkpoint remains available. Without a checkpoint, recovery starts the affected partition from the beginning. The final attempt can exhaust the retry budget.
- The authenticated lease owner reports `power_policy` through the existing retry path. The controller fences the attempt by ownership and database time. Closing the attempt and scheduling the retry are atomic. A lost connection falls back to lease expiry. A replacement must pass the normal health, compatibility and resource checks and receives only verified checkpoint progress.
- The controller requests an ETA sample after a power observation or handoff. Sampling is coalesced and the regular ETA cadence continues.

Battery levels are optional. A missing initial level permits threshold-only participation. Once a low battery has been observed, a missing sample retains the restriction until a valid reading returns. Charging-only mode requires a positive charging reading. A full battery reported as not charging and devices that cannot report charging remain restricted in this mode. Resume after a low battery normally requires two percentage points above the highest configured threshold, capped at 100.

Upgrade the controller before enabling the worker power policy. A hard stop is cooperative and observed on the local execution watchdog. Very short power interruptions between samples may escape detection. The prototype uses the platform battery reader and retains a single worker execution slot. All new tests use synthetic values, with no physical discharge test.
