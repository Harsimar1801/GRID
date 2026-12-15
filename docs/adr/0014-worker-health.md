# 0014 · Worker health and lease independence

Accepted 2026-12-14. Extends [worker authentication](0006-worker-security.md), [lease recovery](0009-task-queue.md) and [adaptive admission](0011-adaptive-scheduling.md).

> See [ADR 0020](0020-execution-consistency.md) for current submission, session fencing, checkpoint and replay rules. Registration replacement blocks further writes from the old session.

## Policy

Migration 010 stores the controller policy on the cluster row. Use one policy per schema. Restart the controller to change settings and let workers reconnect. Upgrade workers before changing cadence because older agents always send at ten seconds. Updated workers accept the controller's whole-second interval at registration and fall back to ten seconds for older servers. A slow hardware sample runs independently from the acknowledged stream. Heartbeat and telemetry frames still share one transport, so congestion can delay either.

| Controller environment setting | Default | Bounds |
| --- | --- | --- |
| GRID_HEARTBEAT_INTERVAL | 10s | Whole seconds from 1s through 60s |
| GRID_HEARTBEAT_SUSPECT_AFTER | 3 | At least 2 intervals, below the offline threshold |
| GRID_HEARTBEAT_OFFLINE_AFTER | 6 | Above suspicion, at most 60 intervals |
| GRID_SCHEDULER_TELEMETRY_TTL | 90s | 1s through 1h. Allow margin above the worker's GRID_TELEMETRY_INTERVAL, which defaults to 1m |

The PostgreSQL view uses the statement clock and counts whole intervals since the latest accepted heartbeat or, initially, registration. The counter can briefly read one while a normal frame is in flight. One missed interval alone has no effect. A poll changes last_seen but cannot hide a failed heartbeat stream. No worker clock is trusted. With the defaults, 20 seconds of silence blocks new claims, 30 seconds triggers suspicion and 60 seconds marks the worker offline.

The first matching row determines the reported state.

| State | Condition |
| --- | --- |
| OFFLINE | Explicit unregister, credential revocation or heartbeat timeout |
| SUSPECTED | Silence reaches the suspicion threshold |
| DRAINING | Operator requested a drain for this identity |
| DEGRADED | Two or more intervals of silence or resource telemetry expired |
| BUSY | An assigned task is still leased or running in the queue |
| ONLINE | Remaining registered workers |

Before the first telemetry sample the registration time starts a grace period of one TTL. After expiration the API hides the profile and retains its receipt timestamp. A fresh sample clears telemetry degradation. Health is independent of execution capability and contribution limits. Both the direct queue and adaptive ranking require ONLINE before assigning new work. A worker under drain may finish existing assignments. The drain flag persists across sessions until an operator clears it. Automatic recovery cannot opt a machine into participation.

## Failure and recovery

A broken connection alone does not record a graceful departure. The agent cancels its local execution context on stream failure, backs off with jitter and obtains a new session on reconnect. A valid current-session heartbeat can also clear a timeout. Unregister fences that session immediately. Revoked credentials require operator intervention. Re-registration resets heartbeat, telemetry and polling interest and preserves any active task ownership.

Only task lifecycle transactions change task state. No health transition renews, cancels, expires or transfers a lease. A worker marked OFFLINE may still own an unexpired lease. It may report using the existing authenticated lease fence. A fresh heartbeat cannot extend a deadline or authorize a stale report. After expiration, the recovery loop applies the existing retry policy. The queue can still show a task occupying the slot until recovery processes it.

## Observability

The authenticated [worker API](../CONTROLLER_API.md) reads live health. For change events, trusted database clients can run `LISTEN grid_worker_health` and filter by cluster_id. The PostgreSQL channel is visible database-wide. The JSON payload contains event (`worker_health_changed`), cluster_id, worker_id, previous, health, reason, missed_heartbeats and observed_at. It excludes credentials, session IDs and task data.

Registration, heartbeat, telemetry, assignment, drain and departure writes evaluate changes in their transaction. The controller also checks at startup and every second for timeouts and task completions, skipping locked workers until a later pass. It serializes event publication on the worker row. The persisted last published state only suppresses repeated events. Neither scheduling nor listing waits for the sweep. Notifications arrive on commit and have no replay. Brief intermediate states may be missed between sweeps. Refresh the worker listing after subscribing or reconnecting. The sweep scans the registry, so benchmark larger clusters before increasing its frequency.
