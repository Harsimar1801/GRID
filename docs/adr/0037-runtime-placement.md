# 0037 · Runtime-aware placement on private workers

Accepted for Prototype 2 private testing on 2026-12-16.

## Context

The dataset scheduler estimates work from input bytes. Several general-purpose invocations have zero network input and a large CPU cost. Every existing approval also names a single worker, leaving no permissible alternatives. Runtime inventory originally proved only a pinned image and a successful version probe. A missing local project or Python dependency receipt could consume an attempt.

## Decision

Keep the existing required `worker` field. The owner and controller can opt into an ordered list of up to 15 additional distinct IDs and an optional CPU architecture. The approval digest includes these new fields when present. Each listed worker must install exactly the same approval locally, enable participation, prepare its image and request work with its own authenticated registration. A list entry alone grants no lease. Empty optional fields preserve previous approval hashes. The signed CSV adapter keeps its separate manifest rules.

Extend the existing private runtime inventory RPC with image architecture, the digest of one locally ready invocation, ZIP length, dependency count and a verified build-cache hint. No project bytes, command strings, bundle paths or credentials enter discovery. The worker inspects the configured ZIP, verifies its SHA-256 and checks the Python dependency receipt where applicable. It probes the build-result cache with the existing content key and artifact verifier. It refreshes inventory after successful build calls. Repeated requests are coalesced. Inventory is advisory and can go stale between samples. Keep all execution checks and artifact verification in the sandbox.

Use the controller's clock for inventory age and PostgreSQL locking for claims. The queue derives requirements from the immutable job, applies hard exclusions and scores eligible idle workers only. The selected worker must claim in its own session. A losing poll can save a pending preference, then consider unrelated dataset jobs. A preference confers no authority. The existing pending-route trigger removes it at lease or cancellation. Never reassign a live attempt. On retry, the queue reevaluates the current cohort. The existing claim transaction records the explanation and attempt together. No new SQL schema or network listener is required.

## Consequences

- Upgrade controllers and workers together after draining existing work. An agent missing the new evidence remains usable for datasets. Exact matching omits automatic emulation, downloads, dependency installation and runtime substitution. Different pins or runtime versions require separate invocations.
- Fresh storage and RAM observations are estimates of available capacity, not reservations. The worker state volume may differ from the temporary staging volume. Docker and host disk faults remain possible. The configured CPU and memory ceilings are enforced again at execution.
- The scheduler trusts authenticated participants to report their local state. An incorrect hint can misplace work or cost an attempt. A hint cannot replace mutual TLS, exact approval, private worker identity, the lease, checkpoint restrictions or result fencing.
- The scheduling decision estimates worker service through delivery of the result to the controller. It is separate from the dataset job ETA model and cannot predict the operator's eventual download time.

[Scheduling model and deployment](../RUNTIME_SCHEDULING.md) · [Execution consistency](0020-execution-consistency.md) · [Runtime inventory](0028-worker-runtime-profiles.md)
