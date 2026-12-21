# GRID roadmap

Prototype 1 remains the default. Prototype 2 is under [private lab release review](PROTOTYPE_2_RELEASE_NOTES.md). Physical verification remains pending for both prototypes. [Prototype 3](PROTOTYPE_3_ROADMAP.md) is in development with [bounded application graphs](PROTOTYPE_3_STATE.md). Prototype 4 remains a proposal.

| Stage | Permitted capability | Gate to completion |
| --- | --- | --- |
| 1 · Distributed dataset processing | Trusted private CPU workers run built-in deterministic operations on independent immutable partitions. Persist task results and retry unfinished partitions. | Reproducible multi-host runs, measured resource enforcement, adaptive admission, verified recovery during worker loss and controller restarts. |
| 2 · General-purpose remote execution | Reviewed, signed and isolated stateless work packages with explicit input, output, filesystem and network grants. | Sandbox, resource quotas, revocation, per-node identity and audit reviewed and tested on each supported OS. No host shell interface. |
| 2.5 · Private overlay transport | Optional Tailscale IPv4 for the existing worker protocol with explicit device and worker approval. | Verify real devices across networks, scoped tailnet access, manual pairing and reconnection. [Private trial guide](TAILSCALE_PRIVATE_TRIAL.md) |
| 3 · Distributed applications | Coordinate multiple isolated components, dependencies, service discovery, backpressure and restart policies. | Proven failure containment, placement and resource fairness. No claim of transparent live migration. |
| 4 · Stateful process migration | Explore controlled checkpoint, transfer and resume on compatible hosts for supported runtimes. | Validate state compatibility, quiescence, encrypted snapshots, rollback, fencing of old owners, and external side-effect handling. |

## Next milestone within Prototype 1

1. Extend [managed workload submission and results](WORKLOADS.md) with result retention and object-backed outputs for larger partitions and global reductions.
2. Run the [private LAN trial plan](MULTI_DEVICE_TEST_PLAN.md) using the [worker-only listener](adr/0025-private-lan-worker-listener.md) and local operator access. Measure [container resource enforcement](ISOLATION.md), host overhead and transfer costs on Windows and Linux. Review separate signing and runtime accounts and scoped operator access before broadening use.
3. Compare [adaptive scheduling policies](SCHEDULING.md) on measured multi-host workloads. Add renewable leases with upper bounds, heartbeat loss tests and resource pressure policies beyond the current single-slot model.
4. Exercise forced worker loss, controller restart, network partitions, storage failures and Redis outages across hosts. Prove that completed partition results survive each failure and measure recovery time. Add backup and restore drills.
5. Exercise the [desktop worker](DESKTOP.md) on clean Windows installations and validate Linux packaging, tray behavior and remote-work indicators. Extend dataset processing with bounded, reviewed partition and aggregation semantics.

No prototype authorizes arbitrary unsandboxed execution. Paid services and AI dependencies remain out of scope.
