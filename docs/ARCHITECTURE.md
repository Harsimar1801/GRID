# GRID architecture

The composition roots are in `cmd/`. Internal packages expose narrow Go interfaces. The database schema and gRPC contract version independently.

```mermaid
flowchart LR
  CLI[grid CLI] -->|Submit / Inspect| C[Go controller]
  API[Operator REST client] -->|Registry / jobs / tasks| C
  UI[Next.js operator console] -->|REST and live events| C
  D[Tauri worker desktop] -->|Local profile and private process pipes| W
  W[Opted-in Go worker] -->|Mutual TLS / registration / heartbeat / telemetry| C
  W -->|Claim / FetchInput / Report| C
  W -->|Read-only file| I[Isolated predefined dataset operations]
  C -->|Read leased input| B
  C --> S[Scheduler]
  S --> P[(PostgreSQL)]
  C -->|Plan and checkpoint| P
  C --> R[Recovery sweep]
  R --> P
  C --> E[Job ETA sampler]
  E --> P
  C -->|Publish readiness| N[(Redis)]
  N -->|Hint to waiting claims| C
  CLI -->|Demo inputs| B[(S3 objects)]
```

| Boundary | Responsibility |
| --- | --- |
| `api/grid/v1`, `gen/grid/v1`, `internal/transport` | Protobuf definitions, generated bindings, verified TLS, worker identity checks, operator authentication and deadlines |
| `cmd/controller` | Migrate, bind listeners, run recovery and coordinate shutdown |
| `internal/controller` | Validate RPCs, handle registration and lifecycle requests, expose probes, REST API and console feed |
| `internal/workload` and `workload/dataset` | Plan partitions and execute a known adapter over a streaming source |
| `internal/ingest` | Validate streamed datasets and coordinate the PostgreSQL catalog and S3 object storage |
| `internal/partition` | Plan deterministic record ranges and verify their contents during streaming |
| `internal/scheduler` | Admit one-slot offers and acquire eligible work through the queue interface |
| `internal/eta` | Forecast job completion from measured throughput, assignment state, queue order and recovery progress |
| `apps/desktop`, `cmd/worker --desktop` | Local consent, process lifecycle, resource settings and bounded status projection |
| `internal/worker` | Persist identity, maintain a session, stage leased input and monitor execution |
| `internal/sandbox` and `cmd/grid-lines` | Enforce local Docker policy and run the compiled dataset allowlist |
| `internal/storage` | MinIO SDK and S3 path-style object reads, bucket setup and demo uploads |
| `internal/execution`, `checkpoint`, `recovery` | State vocabulary, partition report contract and bounded expiry reconciliation |
| `internal/postgres` | Embedded migrations, cluster and worker registry, atomic lease ownership, checkpoint persistence, cancellation and rollup |
| `internal/config`, `notify` | Role-based configuration, structured logging and optional Redis wakeups |

## Durable lifecycle

The following view applies to both prototypes. Dataset partitions and approved runtime tasks share the same durable ownership boundary. Review the separate owner approval and execution paths in the [Prototype 2 architecture](PROTOTYPE_2_ARCHITECTURE.md).

| Entity | Allowed moves |
| --- | --- |
| Job | queued → running → succeeded or failed. An unfinished job may also be cancelled |
| Task | pending → leased → running → checkpointed → completed. A worker can report directly from leased |
| Retry | leased or running → retrying → leased once the delay expires |
| Sibling abort | Pending, leased, running and retrying siblings fail after permanent failure or retry exhaustion |
| Cancellation | Uncommitted tasks can be cancelled individually or together. Committed checkpoints survive |

Each schema has a durable cluster identity. An opted-in agent registers and streams telemetry. The controller's claim contract requires a session UUID and is exercised by integration clients. Registration survives a controller restart. Worker replacement and claims serialize on the worker row. Cancellation and reporting serialize on the parent job. See the [controller API](CONTROLLER_API.md).

Submission creates the job and all its tasks atomically. Claims prefer higher priority, then older eligible unlocked jobs. Each claim creates an attempt record, captures the worker registration, increments the per-task fencing token and grants a fresh lease. Re-registration blocks old writes without transferring ownership early. The database clock fences stale writers. With Redis enabled, up to 256 empty claims per controller can wait up to 1.5 seconds for a hint. Each wake triggers one fresh authorized database claim. Agents still poll on a two-second cadence. PostgreSQL authorizes every assignment and result.

A final report stores a scalar checkpoint and rolls up progress in one transaction. A checkpoint-only report makes the result durable for later finalization. Recovery runs at startup and every two seconds, processing up to 64 saved checkpoints or expired leases per sweep. Expiry and retryable failures use the same bounded exponential delay policy. The controller acknowledges matching committed outcomes and rejects conflicting ones. See [delivery guarantees](adr/0020-execution-consistency.md).

For managed operations, PostgreSQL stores verified cumulative batch outputs separately from complete partition receipts. A partial save leaves the lease active and the task running. A replacement claim restores the newest compatible boundary. Only a complete partition contributes to job rollup and downloads.

## Decision records

- [0001 · Authoritative execution](adr/0001-authoritative-execution.md)
- [0002 · Adapters and consent](adr/0002-adapters-and-consent.md)
- [0003 · Local stack](adr/0003-local-stack.md)
- [0004 · Controller lifecycle and durable membership](adr/0004-controller-lifecycle.md)
- [0005 · Worker telemetry](adr/0005-worker-telemetry.md)
- [0006 · Worker credentials and stream authorization](adr/0006-worker-security.md)
- [0007 · Dataset ingestion and ownership](adr/0007-dataset-ingestion.md)
- [0008 · Deterministic partition manifests](adr/0008-partition-manifests.md)
- [0009 · Persistent task queue and delivery guarantees](adr/0009-task-queue.md)
- [0010 · Trusted worker execution](adr/0010-worker-isolation.md)
- [0011 · Adaptive placement on durable pull claims](adr/0011-adaptive-scheduling.md)
- [0012 · Predefined workloads on managed datasets](adr/0012-predefined-workloads.md)
- [0013 · Verified, on-demand result artifacts](adr/0013-result-aggregation.md)
- [0014 · Worker health and lease independence](adr/0014-worker-health.md)
- [0015 · Distributed recovery at partition boundaries](adr/0015-distributed-recovery.md)
- [0016 · Application-level batch checkpoints](adr/0016-batch-checkpoints.md)
- [0017 · Dynamic job completion estimates](adr/0017-job-eta.md)
- [0018 · Elastic balancing of pending partitions](adr/0018-elastic-balancing.md)
- [0019 · Worker power policy](adr/0019-worker-power-policy.md)
- [0020 · Fenced execution and idempotent submission](adr/0020-execution-consistency.md)
- [0021 · Computing console and operator read models](adr/0021-computing-console.md)
- [0022 · Local worker supervision](adr/0022-desktop-worker.md)
- [0023 · Prototype 1 data delivery and local participation](adr/0023-prototype-security.md)
- [0024 · Receipt validation and crash cleanup](adr/0024-prototype-remediation.md)
- [0025 · Opt-in private LAN worker transport](adr/0025-private-lan-worker-listener.md)
- [0026 · Locally approved stateless projects](adr/0026-signed-projects.md) and the [Prototype 2 architecture](PROTOTYPE_2_ARCHITECTURE.md)
- [0027 · Versioned workload specifications](adr/0027-workload-specifications.md)
- [0028 · Worker runtime profile inventory](adr/0028-worker-runtime-profiles.md)
- [0029 · Worker isolation and code authorization](adr/0029-workload-isolation.md)
- [0030 · Project package storage and offline dependencies](adr/0030-project-packaging.md)
- [0031 · Owner-approved Python invocations](adr/0031-python-adapter.md)
- [0032 · Owner-approved C and C++ builds](adr/0032-native-adapters.md)
- [0033 · Owner-approved Java builds](adr/0033-java-adapter.md)
