# How GRID runs a workload

```text
Controller PC                                      Participating PC
Browser → local HTTP API                           Owner → GRID Worker
                 │                                              │
           Go controller ←── authenticated TLS / gRPC ───→ Go agent
           │     │     │                                        │
    PostgreSQL   │   Object storage                     Local Docker engine
              Redis                                      Restricted task
```

The Windows controller manager prepares the local dependency containers and starts the controller and static dashboard. The manager uses private process pipes for setup commands and invitations. The worker can run on the controller PC or on a separate trusted host.

1. **Admission.** The operator submits an approved dataset operation or a reviewed runtime invocation. Worker enrollment establishes an identity. A separate owner decision enables participation. Optional runtimes require a pinned image, compatible version, owner approval and an active session.
2. **Placement.** The controller checks worker health, capabilities, contribution limits and resources. Scheduling can factor in preparation, transfer, throughput and past reliability. Performance improvements depend on workload size and cost. More workers can increase overhead.
3. **Execution.** PostgreSQL owns the queue, leases, attempt identities and accepted results. Redis accelerates notifications. The controller uses S3-compatible storage for large inputs and outputs. The agent receives the work assigned to its authenticated session and starts a restricted Linux container.
4. **Commit.** A worker must present current ownership, attempt and lease information. Fencing rejects stale submissions. Work may execute again after interruption. A successful task has one accepted result. The reducer verifies completeness and checksums before producing the final dataset artifact.
5. **Recovery.** An interrupted dataset task can retry from a compatible application checkpoint where supported. Otherwise the affected partition may restart. General workloads follow their declared restart or stage recovery policy. Work can wait for a compatible worker. The design does not preserve arbitrary process memory.

One controller is a coordination dependency. Its database and object volumes require a coordinated backup. Redis can be rebuilt. There is no automatic controller failover in this preview.
