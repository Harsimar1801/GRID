# GRID Prototype 3 security and reliability audit

Phase 67 · 2026-12-21 · development branch `codex/prototype-3-distributed-execution`

## Scope and disposition

Reviewed distributed application admission, runtime placement, intermediate reads, result verification and interruption handling. This was a targeted source review and benign local regression exercise. The environment was one Windows computer with a Linux Docker engine, isolated PostgreSQL schemas, a loopback object store and separate worker certificate identities. No production enrollment, public listener, physical peer or special GPU permission was used.

The two confirmed defects below were corrected. Continue to restrict this preview to consenting participants in trusted private clusters. Drain custom workloads and upgrade workers and the controller together. See [ADR 0054](adr/0054-dag-placement-and-scalar-edges.md).

## Findings

| Severity | Finding and effect | Fix and evidence |
| --- | --- | --- |
| P1 · high | The project graph's authorized downstream worker received the entire predecessor receipt. This could disclose logs, binaries and unrelated files beyond the one declared integer. The sandboxed program itself received only the value. The defect was excessive exposure to the receiving worker. | `internal/controller/input.go` now projects after graph authorization and receipt verification. `internal/workload/paralleljob` and `internal/worker/parallel.go` enforce a canonical bounded signed integer. Original receipts stay on the controller. The synthetic receipt dropped from 87,518 bytes to 2. Scalar, named-file, cross-job, undeclared-edge and end-to-end project checks passed. |
| P1 · high | Without a simulation prefix, whole Monte Carlo jobs verified the estimate against the reported hits but skipped the seeded count check applied to graph shards. An incorrect self-consistent result could commit. | `internal/postgres/attempts.go` checks the deterministic stream for either execution shape. A restored prefix still uses verified incremental advances and the bounded tail. `TestPhase67AutoReplayAndSeedVerification` rejected 411,617 hits for seed 42 and 524,288 samples, accepted 411,618, and accepted the identical replay. Full validation without a prefix incurs controller CPU under the parent lock, bounded by the ten-million-sample limit. |
| P2 · medium | Scheduling had no dependency payload price for several graph joins and mixed whole, shard and reducer history. This could favor a costly remote peer. | Use direct predecessor sizes or the bounded scalar estimate and one latency term per edge. Separate graph kind, fan-in, cache class and relevant task ordinals. The local matrix join priced four receipts at 638 bytes. The isolated custom sink priced two scalar edges at a conservative 28 bytes. |

## Boundaries checked

- **Manifest and consent.** The ZIP and invocation bind the plan. `internal/projectbundle/parallel.go` bounds task count, integer parameters, attempts, filenames and source order. Edges point back in strictly increasing order. Aggregation uses the terminal nodes. Manifest tests exercised malformed edges, path-like IDs and retry limits. No input can add a shell or a peer endpoint. The worker rechecks its local approval and resource offer. A worker presenting the correct hash from outside the approved placement did not receive a claim.
- **Identity and transport.** Controller tests rejected anonymous registration, another worker's identity, an unapproved certificate for the same ID, expired initial enrollment, a wrong CA, a wrong server name and a worker attempting operator submission. Revocation, inventory authorization, registration changes, input cancellation and lease-owner checks passed. LAN and optional overlay certificate tests used local fixtures. They establish no physical connectivity result.
- **Isolation.** Inspected the worker invocation checks and isolated runtime command construction. Policy tests cover restricted privileges, network isolation, CPU, RAM, process limits and the controlled environment. A real Python qualification container tested isolation, timeout, cancellation and cleanup. The four approved example projects used their existing containers. CUDA tests exercise policy and command selection only. No new image was installed.
- **Intermediate access.** `ActiveInput` checks the current registration, task, lease, attempt, ordinal, worker and database deadline. The stream rechecks ownership before sending chunks. The controller requires the current private worker grant. The storage lookup requires the same job, a running child, a declared edge, successful completed parent and verified receipt. Negative tests rejected a sibling outside the declared edge, a negative ordinal, another job, reads after completion and a damaged predecessor digest. Trusted internal store calls are not network authorization entry points.
- **Commit and recovery.** Parent locking and database-clock fencing remain authoritative. One accepted result per task is the invariant. Re-execution is possible. The tests rejected an incorrect sum, allowed identical replay, rejected stale attempts and tested expiry during commit, a damaged checkpoint fallback and restoration after worker loss. Committed predecessors survived the restart test. [Reproduction and results](PROTOTYPE_3_STATE.md#phase-67-adaptive-placement-and-recovery)

## Test exception

One combined race run verified both graphs and then failed while cleaning a Docker test cache. The engine reported unavailable during teardown. The stale test tag was removed after checking its identity. The same strengthened restart test passed in isolation, including cleanup. The underlying cause of the transient Docker error remains open.

## Remaining limits

An authorized worker can lie about capabilities and produce a plausible custom result, native object or frame. Integrity hashes establish binding to the accepted bytes. They cannot prove all computation was honest. The operator remains trusted with the original artifacts. Revocation cannot retract bytes already delivered. Containers share an underlying kernel and depend on trusted image provenance, host and Docker administration. GPU memory accounting is partial. Strict resource enforcement across all physical hardware, host compromise resistance, hostile multi-tenancy, physical LAN/WAN behavior and abrupt host power loss remain unverified. There is no arbitrary process migration or exactly-once execution guarantee.
