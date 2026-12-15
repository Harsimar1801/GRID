# 0010 · Trusted worker execution

Accepted 2026-12-14. Extends [worker authentication](0006-worker-security.md) and [queue ownership](0009-task-queue.md).

## Trusted operation and input

The only allowed operation is the compiled GRID line counter. The operator builds a scratch image locally from the repository. The worker accepts the full local image ID only if it matches the fixed tag and passes an isolated probe. Docker uses the pinned ID and fixed entrypoint. The protocol has no image, command, mount, credential or environment override. No work executes directly on the host.

Claims and reports use the existing authenticated RPCs. After a start acknowledgement the worker requests input through a dedicated mutual TLS FetchInput stream. This extends the earlier metadata-only gRPC boundary. The controller reads object storage on the worker's behalf. Its database query derives the input key from the authenticated worker ID and the running task's live lease. The controller rechecks credential and lease before sending each chunk, at most 64 KiB. Bytes already in transit can arrive after cancellation. Both ends enforce the 256 MiB operation limit. Storage credentials remain local to the controller.

This approach adds controller bandwidth and database reads. The existing execution namespace assumes immutable, operator-provided objects. Input digest pinning, retention and managed partition dispatch remain prerequisites for stronger replay guarantees.

## Enforcement and cleanup

Docker enforces CPU, memory, swap and PID limits. The payload checks cgroup v2 settings, UID and GID 65532, no effective capabilities, seccomp, no-new-privileges, loopback-only networking, read-only root and input, and the restricted output mount before processing. The launch drops all capabilities, disables network and IPC sharing, uses a private cgroup namespace and mounts only the staged input file from the host. The output tmpfs is size-limited, non-executable, nodev and nosuid. Docker's socket is never a workload mount.

The worker uses a fresh Docker CLI configuration directory, a fixed local endpoint and a minimal environment. The container receives only explicit timeout, memory and Go concurrency settings plus standard runtime defaults. Docker log storage is disabled. The worker drains stdout and stderr with a 4 KiB capture cap per stream. It accepts only a bounded numeric result and allowlisted log events. Unknown output and raw input bytes stay out of worker logs.

The execution context spans staging and launch. A repeated start report checks ownership once per second without extending the lease. Cancellation or losing ownership stops the local process and triggers forced container removal. The worker waits up to ten seconds for a pending create acknowledgement and uses a separate eight-second cleanup deadline. Docker auto-removal and an internal watchdog provide additional cleanup after worker loss. An unconfirmed cleanup blocks further local execution.

## Remaining limits

- This design assumes a trusted local Docker daemon, host administrators, reviewed source, build tools and image pin. A digest establishes image identity. Source provenance and signed releases remain operator responsibilities.
- Containers share a kernel with the Linux engine. Daemon access is privileged. Kernel or runtime compromise, side channels and hostile user code are outside Prototype 1's trust model.
- CPU and RAM quotas apply to the workload container. The worker, Docker daemon, filesystem cache outside the container and Docker Desktop VM consume additional host resources. The worker's Go memory target is soft. Independent worker processes have separate limits.
- A worker crash, daemon outage or interrupted create can leave a temporary input or a stopped container. The watchdog starts with the payload. A process that never starts needs manual inspection. Automatic orphan reconciliation is pending.
- Workers remain trusted to report results honestly. A remote cancellation fences commits immediately in PostgreSQL, while local execution may continue until the next ownership check or deadline.
