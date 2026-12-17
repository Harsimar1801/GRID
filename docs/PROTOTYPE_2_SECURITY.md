# Prototype 2 workload security

See the [independent security and reliability review](PROTOTYPE_2_SECURITY_AUDIT.md) and [admission decisions](adr/0044-runtime-admission-audit.md). Limit these adapters to private testing of reviewed, non-sensitive inputs.

**Remote program execution is disabled by default.** The private Python, C, C++, Java and [offline software build](BUILD_WORKLOADS.md) adapters require a matching controller and owner approval for each exact invocation before container-side extraction. A ready runtime profile is inventory only. Passing the local check grants no participation or execution rights. [Python policy](PYTHON_WORKLOADS.md) · [Java policy](JAVA_WORKLOADS.md)

## Monitoring boundary

The [private runtime log](EXECUTION_MONITORING.md) accepts bounded, redacted samples under a running worker's mTLS identity and live attempt proof. Only the loopback operator API serves event data. The operator token is cluster-wide. Submitting a task, knowing an ID or holding a worker certificate confers no log read access. Workloads have no operator credential, network path, reusable log directory or input channel to the controller. Treat program output as untrusted even after filtering. A program can encode sensitive input in logs or artifacts. Do not provide secrets to workloads. Retained receipts can outlive the event journal. [ADR 0038](adr/0038-execution-monitoring.md)

## Threat model

Protect the worker owner's credentials, files, devices and resources, other workers' inputs, and the controller's accepted results. Treat project contents, names, programs, operation fields and container output as hostile. Authentication of a sender cannot make bytes safe. A mistaken or compromised controller may request an unsupported action. The worker applies its own policy before reporting a start or fetching input.

Trust the installed worker binary, the local account and its private settings, the reviewed image including its loader and utilities, Docker CLI and daemon, kernel and host administrator. The private cluster still relies on the controller for data routing and on participating hosts for honest computation. A host administrator can read assigned data or falsify a result. Signatures, checksums and lease fencing cannot prevent that.

Build descriptors, scripts and generated artifacts are untrusted. Each approved profile runs in a disposable container with the ZIP as its only host file mount. Build tools and their child processes share the container boundary. Treat their logs, exit status and artifacts as worker-supplied data. The local cache checks integrity and approval identity but cannot defend against a compromised worker account. No build artifact is automatically executed. [ADR 0034](adr/0034-offline-builds.md)

The CPU video adapter treats media as untrusted. FFmpeg and FFprobe only handle user media inside the approved Linux container. The fixed demuxer disables external data references. Download routes use a committed receipt and verify the complete artifact before serving it. Object staging does not confer task ownership. [ADR 0035](adr/0035-video-adapter.md)

Scientific workers take only bounded numerical data over stdin. The local owner approves the entire configuration and immutable runtime. One PID and explicit thread settings prevent numerical library oversubscription. The controller checks structured numerical results under the existing attempt fence. Statistical consistency cannot establish worker honesty. [ADR 0036](adr/0036-scientific-adapter.md)

## Worker groups

An approval may identify up to 16 workers. Each named owner must opt into the identical invocation and prepare the approved local image. The controller checks the authenticated poll against its local list and the worker verifies the canonical bytes. Video reads and writes require both a listed private identity and the existing active-attempt proof. Local cache observations grant no execution, object access or ownership rights. [ADR 0037](adr/0037-runtime-placement.md)

## Admission

- Participation and execution require local consent and limits. The compiled registry covers dataset processing and separately approved Python, C, C++, Java, [offline software build](BUILD_WORKLOADS.md), video and scientific invocations. The worker independently checks exact adapter IDs and rejects unrecognized assignment fields. Mixed-version controllers must withhold new assignment fields until workers support them.
- The [signed project](PROTOTYPE_2_ARCHITECTURE.md) adds a local signed manifest, worker list, trusted signer, image pin and exact operation check for a numeric CSV summary. A signature cannot authorize source code. Existing predefined dataset operations remain available to participating dataset workers.
- Local runtime preparation checks the owner registry, byte budget and image ID and runs a compiled version probe. Local verification separately requires a ready Python receipt, a matching live cache image, a repeated image approval and an exact program digest. No assignment can invoke either action.
- The operator API stores ZIPs as inert artifacts. Exact invocation approvals and local worker packages are separate requirements. Python dependency preparation sends a version lock to a fixed checker in the approved local image. It never mounts project files or authorizes an entry point. [Package controls and limits](PROJECT_PACKAGING.md)
- General-purpose ZIP approvals are local configuration. Signed, expiring grants bound to a cluster and enrolled key with active revocation remain future work. Stop participation before changing approval files. Treat worker launch directories, local settings and the Docker daemon as trusted.

## Container policy

The table describes the dataset and probe paths. Remote program adapters share the baseline restrictions and use their own approved limits, file mounts and scratch areas. For example, native execution has an executable in-memory directory for the approved compile result. See the [adapter review](PROTOTYPE_2_SECURITY_AUDIT.md) before enabling any profile.

| Control | Dataset and signed CSV jobs | Local runtime probes and verification |
| --- | --- | --- |
| Image | Owner-pinned GRID Linux image with only PATH allowed in image environment | Preloaded Linux image from owner registry, verified by full local configuration SHA-256 ID |
| Compute | One CPU, configured 64–4096 MiB, 32 PIDs, one active task | 0.25 CPU, 192 MiB, 64 PIDs, exclusive cache lock |
| Inputs | Per-task regular files mounted read-only under `/input` | Empty read-only 1 MiB `/input` tmpfs, fixed verification bytes streamed on stdin |
| Variables | Local Go concurrency, timeout and memory settings | `/usr/bin/env -i` with fixed PATH, HOME, TMPDIR and two thread limits. Python can add LC_CTYPE |
| Time | Earlier of worker timeout and lease minus safety margin, with in-image watchdog | 20 s host deadline, 5 s alarm in the Python check, 45 s outer CLI deadline |

Both paths use a local daemon with an empty CLI configuration, Linux cgroup v2 and built-in seccomp. Custom seccomp profiles are unqualified. Docker pulls, image volumes, image health checks, host directory mounts, devices requested by the job, socket forwarding and external networking are disallowed. Containers run as 65532:65532 with all capabilities dropped, no new privileges, private cgroup namespace, IPC disabled, read-only root, no extra swap, 256 descriptors and core size zero. Dedicated `/tmp` (4 MiB) and `/output` (1 MiB) use private noexec, nosuid, nodev tmpfs. Results use bounded channels. Docker logging is disabled. The local probe caps combined output at 4096 bytes and never prints raw diagnostics.

Cancellation stops the attached CLI and triggers a separate bounded force-removal attempt. Create acknowledgement can delay cancellation. Docker also removes exited containers. Dataset cleanup failure blocks the executor. Unconfirmed verification cleanup marks the profile failed if its receipt can be saved. Inspect the daemon and use the [scoped cleanup command](RUNTIME_PROFILES.md) before re-preparing. An unavailable daemon, host crash or failed receipt write can require manual reconciliation.

## Owner-run benign verification

Use the same checkout for review, hashing and building. Follow [profile setup](RUNTIME_PROFILES.md) to review, pin and prepare the Python image first. Review [the embedded check](../internal/sandbox/testdata/qualification.py) before approving its hash. A changed file or line ending requires a matching reviewed build. The local command works with participation disabled.

```powershell
Get-Content internal/sandbox/testdata/qualification.py
$code = "sha256:" + (Get-FileHash -Algorithm SHA256 internal/sandbox/testdata/qualification.py).Hash.ToLowerInvariant()
go run ./cmd/worker runtime verify python --approve $approvedImage --approve-code $code
```

Expect `{"isolation_verified":true}`. The check inspects effective IDs, capabilities, seccomp mode, privilege restrictions, mounts, interfaces, environment, cgroups and rlimits. It writes a sample and computes a sum of squares in ephemeral storage. Test-only sleep cases verify cancellation and cleanup. No uploaded file is run. Local checks consume resources independently of the worker's remote contribution budget. Stop participation first on a constrained machine.

## Residual risk and release gate

Containers share a kernel. This check cannot certify resistance to kernel or daemon defects, side channels, disk or I/O contention, malicious image internals or all denial-of-service conditions. Tmpfs and cgroup limits do not bound all host costs. Docker manages additional system mounts. Noexec does not stop an interpreter from reading data. An image ID pins bytes without establishing provenance. The trusted base image must contain no credentials and must provide the fixed binaries on the approved PATH.

Keep general-purpose execution disabled by default and limit any enabled invocation to a reviewed private fixture. Broader use requires stronger isolation for hostile code, reproducible image provenance, revocable grants, crash cleanup, resource accounting and physical Windows and Linux tests. Repeat verification on each engine and image combination. [Release review](PROTOTYPE_2_RELEASE_NOTES.md)
