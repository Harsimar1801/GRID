# GRID Prototype 2 integration test report

**Phase 49 · 16 December 2026 · `codex/prototype-2`**

The configured suite passed **265 top-level Go tests**, including Prototype 1 regressions and the two controller browser harnesses, with five opt-in performance cases skipped. Project submission and correct outputs were observed across all six Prototype 2 workload categories. A follow-up added GCC C to the real controller path and exercised operator cancellation during a running Python invocation. Both passed in the five-test race run.

## Environment and evidence levels

One Windows 11 amd64 workstation ran Go 1.27.5, a Docker Desktop Linux engine 29.7.2, local PostgreSQL, Redis, SeaweedFS S3 and Chromium. Integration tests used disposable PostgreSQL schemas under the `grid-p2-regression` Compose project. Runtime images were preloaded and pinned by their full local image IDs. There were no physical multi-computer measurements.

- **Loopback controller and worker** means real HTTP, gRPC and worker code on one workstation, with a real Linux workload container. Most controller tests run the controller and Go agent in the test process and inject hardware inventory. The fixture can therefore prove authentication and actual workload execution, with limited hardware and deployment evidence.
- **Local Docker adapter** means execution against a real Docker engine through the worker adapter, outside the controller queue.
- **Scripted peer** means test code sends worker messages to exercise transport, fencing or recovery. The scientific restart scenario begins with a scripted peer and finishes with a real Go agent and NumPy container. PostgreSQL fixtures exercise durable state directly. They are separate from physical trials.

## Workload coverage

| Category | Real controller and worker evidence | Additional local checks and gaps |
| --- | --- | --- |
| Python | `TestPythonAdapter` submits a digest-bound CSV invocation, rejects the wrong approval and a different worker, checks matching prepared dependencies, and observes stdout while the process is running. It verifies lease-scoped SSE access, usage samples, replay and redaction. The sum is 8, the captured program exit is 7 by design, and the verified receipt and artifact contain the reference bytes. The added second submission is cancelled through the operator API while stdout is arriving and leaves no successful attempt. | In-container assertions check 0.5 CPU, 128 MiB, 32 PIDs, non-root and disabled external networking. `TestPythonCancellation` verifies container removal on local cancellation and deadline. Interrupted-input retry uses scripted peers and checks exact bytes without running a program. |
| C and C++ | `TestNativeWorkerEndToEnd/gcc` runs the C17 sum sample and checks stdout and the hash-validated file with value 8. `/clang` runs the multi-file C++17 dot product and checks value 32. Both use submitted project digests and a live prepared worker. The job receipt API returns the produced files. | `TestNativeDocker` covers compile-only mode, compiler failures, timeouts, active cancellation, cleanup and observed cgroup settings. The full-path tests do not attach a native SSE client or download the native binaries through the managed object route. |
| Java | `TestJavaWorkerEndToEnd` submits the reviewed matrix package, prepares its JDK, compiles and runs on the worker, and checks exit zero, stdout and a hash-validated result file with value 32. | `TestJavaDocker` checks dependency constraints, compile/runtime logs, a JVM resource fixture, timeout, active cancellation and cleanup. The controller case checks embedded receipt artifacts. It does not repeat managed object downloads or Java-specific restart recovery. |
| Software builds | `TestBuildWorkerEndToEnd` submits the approved Node.js package. It checks fresh capability and locality, cold stdout in the journal, warm cache status, no reused logs, and the real artifact download with its SHA-256. | `TestBuildDocker` tests each of the five tools, verifies content or expected symbols/classes, tests exact cache reuse, and exercises Node.js limit, cancellation, timeout and cache invalidation cases. CMake, Maven, Gradle and Go did not run end-to-end via the controller in this phase. The interrupted-build recovery fixture uses PostgreSQL to test a durable stage without a live compiler. |
| Video | `TestVideoWorkerEndToEnd` validates media upload, rejects an unlisted worker, executes frame extraction, verifies progress and a 12-entry archive, and checks authenticated artifact retrieval, stale upload rejection, corruption and retention. | `TestVideoDocker` exercises conversions, resize, compression, audio, thumbnail, frames, cancellation, deadline and invalid input. No video-specific controller restart or direct probe of every effective cgroup setting was run. The controller test observes progress. Full live log rendering for video was outside this run. |
| Scientific | `TestScientificWorkerEndToEnd` verifies the approved configuration and matrix result `[17,39]`. `TestStudioBrowser` uses the real console to confirm compatibility, submit the workload, observe terminal execution, download and check the report, and display scheduling evidence. `TestScientificRecoveryAcrossControllerRestart` restores a verified 524,288-sample prefix under a new attempt and matches the deterministic reference. | `TestScientificDocker` checks all six operations, a timeout and cancelled-context rejection. `TestScientificIsolation` inspects generated cgroup, PID and threading settings. The workload did not receive a separate live cancellation or a physical-worker recovery drill. |

### Shared boundaries

- **Project submission and delivery.** `TestProjectPackageStorage` verifies operator authorization, invalid ZIP rejection, validated upload, repeat upload, byte-for-byte download and corruption detection for the controller package store. A package upload stores an object. An approved job uses the owner-provisioned local ZIP, with the submitted digest and exact controller approval checked separately. Python fetches its managed dataset over gRPC, video fetches approved media, and scientific jobs use approved numeric configuration.
- **Worker compatibility.** Preparation and placement tests cover matching pins, detected versions, authenticated worker identity, resource ceilings and inventory freshness. An unprepared peer is rejected in the interrupted-input scenario. Test hosts inject some telemetry. The tests establish matching behavior and do not sample physical Windows-to-Linux compatibility.
- **Cancellation and recovery.** Python operator cancellation was checked during a live invocation. Docker adapter tests provide direct process cleanup evidence. The monitor restart test checks durable cursor replay and operator cancellation for a queued build. Scientific recovery combines a scripted fault, real controller restart, verified checkpoint restoration and real worker execution. Native, Java and video did not get dedicated failover/restart trials. Expired leases, duplicate claims, stale commits and recovery decisions were exercised in the shared state-machine tests.
- **Prototype 1 regression.** The configured suite ran dataset storage and aggregation, isolated execution, joint session and attempt fencing, idempotency, power policy, elastic redistribution, automatic worker-loss recovery, controller restart, console and artifact verification. Its two browser harnesses reported ten console cases and one scientific Studio case. Playwright assertions are recorded separately from Go test totals.

## Phase 50 claim review

Phase 50 release documentation is retained. The table records the evidence boundary and corrections made during this review.

| Phase 50 claim or ambiguity | Phase 49 evidence and disposition |
| --- | --- |
| The release notes printed the Windows installer SHA-256 with an extra leading zero. | `Get-FileHash -Algorithm SHA256` on the existing 14,203,339-byte installer returned `fc20ca3f662821746becc9f7e8de35856fe19afd8c61ed8021d08b4f245655e2`, exactly 64 hex digits. Corrected the release note. The rehash verifies the local file's digest only. |
| The release capability row grouped all offline build tools under local verification without identifying entry points. | Node.js passed the controller, worker and HTTP download path. CMake, Maven, Gradle and Go passed Docker adapter tests. All five remain listed with the now-explicit evidence level. |
| The Windows desktop row mentioned the tray alongside existing native evidence. | The Phase 50 command smoke opened five native views with participation stopped. It did not exercise tray actions. The revised row lists tray behavior as pending. Phase 49 did not run a clean Windows install or upgrade. |
| The original signed-CSV architecture table appeared under the general execution path, and the closing section appeared to deny project archive storage and desktop controls for all of Prototype 2. | The generic project ZIP upload and live Python SSE tests passed. The table now labels its signed CSV scope and links the distinct archive and desktop policies. |
| The release demo and example catalog could be read as coverage of every runtime example. | The demo documents two observed workloads and Phase 50 packaged 13 ZIPs. Packaging confirms valid archives and checksums. It does not execute every sample. Phase 49 exercised the runtime fixtures and the browser's matrix path, with category coverage above. |
| Both prototypes are pending physical verification. | Confirmed. Same-host containers, scripted peers and synthetic scheduling samples provide no physical multi-computer or native Linux qualification. Retained the pending labels. |

## Commands and outcomes

The [benchmark report](PROTOTYPE_2_BENCHMARKS.md) records the exact timed commands, fixture image tags, measurements and limits. Run from the repository root against the disposable setup in the [README](../README.md#verification). Use `GRID_TEST_CLUSTER=true`, the disposable database and S3 settings, the local image pins, an absolute built `GRID_TEST_CLI_BIN` and `GRID_TEST_WEB=true` with `GRID_TEST_CHROMIUM` for the configured suite.

```powershell
go test -p 2 -json -count=1 -timeout 18m ./...
go test -p 1 -count=1 -v -timeout 6m ./cmd/controller -run '^Test(NativeWorkerEndToEnd|PythonAdapter)$'
go test -race -p 1 -count=1 -v -timeout 5m ./cmd/controller -run '^Test(PythonAdapter|NativeWorkerEndToEnd|WorkerCancellationAndTimeout|ReportRequiresLeaseOwner|MonitorRestartAndOperatorCancel)$'
go vet ./...
go build ./...
git diff --check
```

- The configured initial suite exited 0 with 265 top-level passes and five skips. The suite started before the supplemental test edits. The skips were `TestGRIDBench`, `TestPerformanceQueue`, `TestPerformancePartitionSizing`, `TestPerformanceSortScaling` and `TestPerformanceStages`.
- The first focused run passed both native subcases and failed its added Python check. The SSE event matcher assumed compact JSON and missed stdout even though the worker completed. Typed parsing fixed the harness and the benign program kept a four-second window for observation. The clean race run passed all five top-level tests, including the corrected Python cancellation, both native toolchains, owner rejection and stream restart.
- The measurement run passed 15 controller test invocations and three five-profile Docker build matrix invocations. Source changes in Phase 49 are test-only. Vet, the Go build and whitespace checks passed. Raw logs are local ignored files under `.tools/p2-phase49-*`.
- Physical verification, native Linux execution, clean Windows install and upgrade, and long-running mixed workload qualification remain pending. Release readiness remains private lab review.
