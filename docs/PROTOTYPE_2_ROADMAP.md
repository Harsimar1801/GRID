# GRID Prototype 2 roadmap

[State](PROTOTYPE_2_STATE.md) · [Architecture](PROTOTYPE_2_ARCHITECTURE.md) · [Release review](PROTOTYPE_2_RELEASE_NOTES.md) · [Prototype 3 proposal](PROTOTYPE_3_ROADMAP.md)

| Stage | Work and exit criteria | Status |
| --- | --- | --- |
| Foundation | Opt-in signed manifest, image pin, dual approval, authenticated runtime discovery and submission, durable selection and sandboxed numeric summary. Keep Prototype 1 paths available. | Implemented locally |
| Workload contract | Versioned specifications and a compiled adapter registry with migration and compatibility coverage. Register existing dataset execution only. | Implemented locally |
| Worker runtime inventory | Owner-approved local image preparation, storage accounting and authenticated capability reporting. | Implemented locally |
| Isolation foundation | Restrict launch options, reject unauthorized assignments and verify the container policy with an owner-approved local fixture. See [security gates](PROTOTYPE_2_SECURITY.md). | [Local security review](PROTOTYPE_2_SECURITY_AUDIT.md). Approved private testing only, disabled by default |
| Project packaging | Validate and store inert Python projects as ZIPs. Verify exact dependency locks against a worker-owner-approved offline image. | Implemented for Python |
| Approved Python invocations | Run a pinned ZIP with a locally approved dataset and parameters. Use existing lease and result fencing. | Private testing with explicit opt-in |
| Approved C and C++ invocations | Compile through a prepared GCC or Clang profile. Optionally run the verified executable in a second container. | Private testing with explicit opt-in |
| Approved Java invocations | Compile against an owner-approved JDK and pinned JAR dependencies. Verify and run the generated JAR in a second container. | Private testing with explicit opt-in |
| Approved offline builds | CMake, Maven, Gradle, Go and Node.js templates, owner-local verified result cache and fenced receipts. [Guide](BUILD_WORKLOADS.md) | Private testing with explicit opt-in |
| CPU video processing | Six typed FFmpeg operations, whole-file worker isolation, fenced progress and verified artifact streaming. [Guide](VIDEO_WORKLOADS.md) | Private testing with explicit opt-in |
| CPU scientific computing | Six typed NumPy and SciPy operations with bounded numerical checks, explicit seeds and worker benchmarks. [Guide](SCIENTIFIC_WORKLOADS.md) | Private testing with explicit opt-in |
| Runtime-aware scheduling | Explicit worker groups, admission by prepared profile, architecture and resource limits, cache and transfer-aware cost estimates and durable placement explanations. [Guide](RUNTIME_SCHEDULING.md) | Local tests and simulated comparisons |
| Execution monitoring | Authenticated live output, stage and usage samples, replay, bounded retention, cancellation and log isolation. [Guide](EXECUTION_MONITORING.md) | Implemented locally |
| Workload artifacts | Task-scoped manifests, verified object storage, fenced media uploads, quotas and cleanup. [Guide](ARTIFACTS.md) | Implemented locally |
| Runtime recovery | Explicit replay policy, durable stages, compatible reassignment, build promotion and deterministic Monte Carlo restoration. [Guide](RUNTIME_RECOVERY.md) | Local restart and reassignment tests |
| Operator CLI | Profile-backed authentication, packaging, workload control, live logs and verified downloads. [Guide](CLI.md) | Implemented locally |
| Web console | [Workload studio, registry, execution monitor, artifact explorer, worker capabilities and scheduling evidence](PROTOTYPE_2_ARCHITECTURE.md#web-console) | Local browser integration |
| Desktop worker | [Runtime preparation, owner consent, telemetry, local cancellation and cleanup](DESKTOP.md#runtime-setup) | Windows-first |
| Private lab gate | Complete the [physical test plan](MULTI_DEVICE_TEST_PLAN.md). Verify clean installs, identity revocation, enforced limits and recovery on Windows and Linux. Rehearse backup restoration. Measure placement and transfer costs on heterogeneous workers. | PENDING PHYSICAL VERIFICATION |
| Project lifecycle | Bind approvals to cluster and enrolled key, support multiple versioned packages, rotation, expiry, explicit revocation, audit and revocation during active work. Test changed policy across restarts, split membership, retries and stale reports. | Planned |
| Additional CPU runtime | Review a second stateless computational adapter and its input schema. Require reproducible offline builds, dependency lock, provenance and explicit filesystem, output and resource grants. Reject unrecognized grants. Exercise isolation independently on every target platform before enabling. | Gated |
| Distribution and operations | Add immutable signed bundle storage, authorized range transfer, bounded extraction, owner-visible approval UI and cluster-wide storage capacity planning. Test corruption, interrupted downloads, cross-worker access controls and cleanup. | Planned |
| Optional GPU | Probe vendor, driver compatibility and memory without reserving devices. Require explicit device consent, enforcement and isolation evidence. Treat unsupported capability as unavailable. | Deferred |
| Release review | Repeat Prototype 1 regressions and the physical matrix, document performance and recovery limits, and independently review authorization, isolation, revocation and artifact integrity. | Blocked on evidence |

The first stage can proceed while hardware testing is pending. Leave general executable submission disabled. Multi-service applications and arbitrary process memory migration are outside this prototype. No paid services or AI dependencies are required.
