# 0026 · Locally approved stateless projects

Accepted for Prototype 2 development on 2026-12-16. General code execution remains disabled.

## Context

The [independent audit](../PROTOTYPE_1_AUDIT.md) requires signed packages, explicit grants and per-platform evidence. The [fix report](../PROTOTYPE_1_FIX_REPORT.md) and [performance report](../PERFORMANCE_ENGINEERING_REPORT.md) cover local execution. They leave physical verification open. We can exercise admission, identity and recovery using an already reviewed calculation without extending the sandbox's executable surface.

## Decision

The operator and each participating owner independently install one signed configuration and pin its Ed25519 public key. The only initial adapter is `grid.cpu.v1`. Its compiled grants cover one CSV numeric summary, read-only staged input, the existing bounded output location, one pinned Linux image and no network, GPU, host paths or dependency downloads. An enrolled worker must appear in the signed list and still opt into execution.

Use the same operator REST boundary and authenticated worker RPCs. The controller checks the enrolled identity against the signed allowlist before projecting a capability into a claim. The worker checks the exact digest, local executor image and generated operation before reporting started. The digest identifies both the manifest and the approving public key. A hash alone cannot grant membership.

Store the project digest with the job, include it in submission deduplication, and match it again on each claim, including recovery. PostgreSQL limits eligible jobs before priority selection. Adaptive scoring and ETA apply the same constraint. Registration clears the last advertised capability. [ADR 0020](0020-execution-consistency.md) continues to govern all writes.

## Consequences

Dataset APIs and clients keep their existing behavior. Legacy workers omit the new fields. Use one controller generation per database. Never downgrade controllers with outstanding projects. A local policy change requires restart and does not cancel live leases. Cancel affected jobs and revoke worker credentials before retiring an approval. Keep approved packages available for restart. A new signature policy or changed manifest needs a new submission.

A signature establishes provenance under a pinned key. It cannot attest a remote machine or validate its answers. Owners still trust the private controller for ordinary Prototype 1 operations. Per-cluster signer revocation, executable bundles, new isolation grants and GPU use require separate decisions and test evidence.
