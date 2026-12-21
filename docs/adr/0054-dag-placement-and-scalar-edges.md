# 0054 · DAG placement and scalar dependencies

Accepted for Phase 67 on 2026-12-21. Extends [0053](0053-parallel-compute.md) and preserves [0020](0020-execution-consistency.md).

## Decision

A custom project edge grants one bounded integer from the declared output. The controller verifies the original same-job receipt, parses the approved output and streams only its canonical decimal encoding. The existing authenticated, resumable FetchInput stream hashes those bytes. A worker rejects noncanonical or out-of-range values. Controller-side commit validation independently derives the aggregate from original receipts. Native unit linking, rendering, video and scientific graphs retain their typed dependency formats.

The custom edge payload changes for this development branch. Drain custom graphs and upgrade controllers and workers together before admitting new ones. Mixed Phase 66 and 67 custom graphs can fail at decoding. There is no fallback that grants a full receipt. No protobuf field, persisted receipt, database schema or existing release changes.

## Placement and replay

The scientific submission API accepts an explicit `execution=auto` option. Compare equivalent plans only for an approved matrix or Monte Carlo problem. Always retain every parameter in a sweep. When comparable measurements are absent, use one whole invocation for equivalent plans. Explicit parallel mode remains available for calibration. Normalize the auto submission identity before reserving its idempotency key. A replay retains the first committed topology even after capacity changes.

Workers still poll. Pending preferences, recent service observations and estimated busy times confer no rights. Only an eligible, idle, authorized poller can receive an attempt. A bounded delay can leave a source queued when waiting for a faster peer should shorten completion. The controller never transfers a live lease. No private-network listeners, uploads, runtime permissions or enrollment mechanisms were added.
