# GRID Prototype 3 roadmap

**In development.** The [first implementation](PROTOTYPE_3_STATE.md) coordinates a bounded graph of approved dataset operations on consenting workers. The broader milestones below remain design and verification goals. [Prototype boundaries](ROADMAP.md) · [Prototype 2 release review](PROTOTYPE_2_RELEASE_NOTES.md)

| Milestone | Design and exit evidence |
| --- | --- |
| 1 · Application contract | Define versioned manifests for component identities, dependency graphs, resources, data and output grants, health and restart policies. Reject unknown permissions and cyclic start dependencies. Demonstrate backward compatibility with existing workload specs. |
| 2 · Multi-component admission | Extend worker-owner consent and runtime eligibility to named components. Define placement constraints, concurrency budgets and bounded retries. Prove that unsupported or revoked permissions block admission and that remaining healthy components retain valid ownership. |
| 3 · Private service communication | Design authenticated service identity, scoped discovery, explicit peer and port allowlists, backpressure and expiry. Verify default-deny behavior and tenant and host boundaries before enabling communication. |
| 4 · Coordinated lifecycle | Persist component and application state in PostgreSQL. Define readiness, ordered startup and shutdown, cancellation and recovery. Test failed components, partitions, repeat delivery and restart with fault injection. |
| 5 · Pilot and review | Test small reviewed applications on physical Windows and Linux workers. Measure capacity, fairness, transfer cost and recovery. Repeat Prototype 1 and 2 regression suites and document deployment and rollback. |

Prototype 2 prerequisites include repeatable physical results, owner-revocable expiring approvals, reviewed image provenance, workload-level resource accounting and an isolation review for any new network permissions. Arbitrary process-memory migration belongs to the separate Prototype 4 proposal.
