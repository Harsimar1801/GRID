# GRID Prototype 3 · Development state

Development branch `codex/prototype-3-distributed-execution` starts at the published v0.2.5 source `f0e481f`. Phase 63 introduced finite application graphs. Phase 64 added distributed video and image processing. Phase 65 added distributed native builds and Blender frame rendering. Phase 66 added parallel numerical work and approved project graphs. Phase 67 adds adaptive placement and verifies graph recovery and access controls.

## v0.3.0-dev source milestone

Public installer packaging, GitHub Release publication and production website changes are deferred until Prototype 4 is complete. The source milestone includes the Prototype 3 implementation, essential packaging defect fixes already verified during Phase 68, and the integration fixture update below. The v0.3.0 public website and distribution assembly edits are retained in the local review snapshot and working tree. The development branch uses the existing download catalog.

The suite uses local runtime image IDs and a disposable PostgreSQL, Redis and object storage stack. Real containers and independently authenticated agents run on one Windows development PC. Use the fixture documented under [Phase 67](#phase-67-adaptive-placement-and-recovery) and substitute the current local image pins. Simulated worker loss, local link faults and certificate tests do not verify physical peers.

```powershell
go vet ./...
go test -p 3 -count=1 ./...
go test -race -count=1 -v -timeout 6m ./internal/postgres
go test -p 1 -race -count=1 -v -timeout 18m ./cmd/controller -run '^(TestDatasetStorage|TestWorkloadSpecificationAPI|TestApplicationTree|TestAdaptiveImageBatches|TestDistributedVideo|TestDistributedNativeGraph|TestDistributedBlenderGraph|TestPhase66ScientificGraph|TestPhase66ApprovedProjectGraphs|TestPhase67ConcurrentGraphsRestart)$'
go test -p 1 -race -count=1 -v -timeout 6m ./cmd/controller -run '^TestDistributedVideo$'
gofmt -l cmd internal
git diff --check
```

The full Go suite passed 39 packages. PostgreSQL passed 83 tests with one opt-in queue performance test skipped. The first controller run's distributed video case reached two committed segments after reassignment and then hit the 135-second fixture deadline before assembly. The video fixture now allows four minutes for setup, workload execution, reassignment and playback verification. Its lease and worker execution limits and its result assertions are unchanged. The isolated video rerun passed in 68.54 seconds, including reassignment, assembly, playback and checksum checks. The other nine selected controller tests passed in the combined race run. That run covered dataset storage, dataset DAGs, image batching, scientific graphs, all four approved project languages, native compilation and linking, Blender, concurrent restart recovery and workload submission. Test logs are under `.tools/p68-milestone-*.log`. Physical LAN, WAN and GPU verification remain pending.

## Phase 68 release candidate

Phase 67's independent restart rerun, receipt checks and security audit support the release review. Reused prior workload integration evidence and ran targeted release regressions. The final v0.3.0 Windows x64 builds fix a reserved Redis port startup failure and remove known obsolete dashboard files during upgrade. The eight verified release assets and draft metadata are under `dist/windows/technical-preview/0.3.0/github/`. [Release report and exact checks](PROTOTYPE_3_RELEASE_REPORT.md) · [Release notes](preview/v0.3.0/RELEASE_NOTES.md) · [Installation](preview/v0.3.0/INSTALLATION.md) · [Workloads](preview/v0.3.0/WORKLOADS.md)

Fresh installation, dataset and Java execution, checksummed downloads, restart, first-launch UI and uninstallation passed on one development Windows PC. The workload upgrade from v0.2.5 preserved the original artifact and enrollment identity. The v0.2.0 package upgrade also passed. Its isolated run checked installation, profile retention and removal. The site remains in pending mode. Physical LAN and WAN, clean Windows and CUDA device tests remain pending. Public packaging, release publication and website activation are deferred until Prototype 4 is complete.

## Phase 67 adaptive placement and recovery

Checked the prior records against `.tools/p65-e2e-race.log` (native, Blender and unit-cache passes), `p65-web-final.log` (12 browser passes), `p66-race-e2e.log` (science and project groups), `p66-named-output.log`, `p66-migration.log` and `p66-web.log`. The four project languages were exercised again because their dependency wire format changed. No media, Blender, desktop, website or unrelated package suite was rebuilt or repeated.

### Delivered behavior

- [ADR 0054](adr/0054-dag-placement-and-scalar-edges.md) · [Security and reliability audit](PROTOTYPE_3_SECURITY_AUDIT.md). Upgrade controller and workers together after draining custom graphs. No schema migration is needed. Only a canonical declared integer travels over a custom edge. The controller verifies the original receipt and the worker verifies the stream digest. Whole Monte Carlo results without a checkpoint now undergo seeded count verification too.
- Existing runtime placement still requires fresh worker observations, compatible architecture and version, exact approval, ready image, sufficient CPU, memory, storage, healthy participation and a free slot. Device selection is bound to the approved invocation and local qualification. CPU remains the default. Cached projects, prepared dependencies and warm build state continue to affect estimates. Native and custom history now matches the exact ordinal. Previous durations can reflect local object reuse. No remote cache hit is assumed.
- Graph cost uses direct predecessor receipt lengths or a 14-byte upper bound per custom integer. Transfer is estimated bytes divided by observed network throughput plus one RTT per fetch. The priced return path uses estimated result bytes and RTT. The last 32 closed attempts per candidate are filtered by exact approval, application kind, fan-in and build cache class. This separates shards, whole invocations and joins. Projections and estimates never authorize access.
- For elastic completion-time placement, compare an idle candidate with the estimated time for a compatible busy peer to finish and process the remaining independent sources serially. Require positive service history on the busy peer, a short remaining wait and a gain exceeding both policy thresholds. Defer only during the idle worker's first poll window. Fair-wait precedence, cooldowns and live leases are preserved. This is a bounded heuristic. Starvation freedom under endless higher-priority traffic is unproven.
- The scientific API supports `POST /v1/workloads/specifications?execution=auto` for an approved parallel plan. Without history, prefer the whole matrix or Monte Carlo invocation. Otherwise split only with at least two estimated available peers and projected savings above both 250 ms and 15%. Use whole time versus ceil(shards / peers) times mean shard time plus the larger of mean join time and a conservative transfer floor. Explicit `single` and `parallel` remain available. Sweeps retain every requested bound. Mode and exact approval identify an auto replay even if capacity changes. No custom code is rewritten or automatically decomposed.

### Local results

Windows amd64, Core i5-12450HX, Go 1.27.5, Docker Linux containers. Two in-process agents with separate mTLS identities and simulated hardware profiles used the same computer. Disposable PostgreSQL, object storage and Redis ports were 19267, 19268 and 19269 on loopback. The service fixture used real HTTP, gRPC and Docker. Merely having Redis available does not demonstrate Redis failover.

| Measurement | Baseline | Phase 67 |
| --- | ---: | ---: |
| 16-candidate completion-time decision, median of 3 | 35.412 µs | 9.802 µs |
| Allocations per decision | 34 | 19 |
| Bytes allocated per decision, median | 4,226 | 1,601 |
| Declared scalar from a Python receipt containing a 64 KiB unrelated report | 87,518 payload bytes | 2 payload bytes |
| Small matrix on this host | Phase 66 whole 3.35 s, forced graph 5.19 s | Auto 3.289 s, forced graph 6.797 s |

The scheduler microbenchmark excludes PostgreSQL, network and execution. A fixed-width lowercase SHA-256 syntax check reduced the median to 12.556 µs. Retaining only the winning decision detail on the heap brought it to 9.802 µs. Byte substitution tests confirmed equivalence to the original validator. Edge bytes exclude transport framing. The projected edge still requires controller parsing (median 764 µs versus 814 µs for legacy parsing in the paired microbenchmark). The matrix used four source blocks and a 638-byte join, or one whole operation. These are individual, warm-image observations. Forced distribution was slower here. No physical speedup is inferred.

The two concurrent Monte Carlo jobs both produced 2,120,645 hits from 2,700,013 samples and the estimate 3.141681169683257. The test paused two agents at durable checkpoints, let one sibling commit, observed another job running, stopped one agent and restarted the actual controller in the test process on its original endpoints. The surviving agent resumed the lost shard on attempt two. The completed sibling retained its original attempt. Each graph had three unique successful receipts with matching SHA-256 and a join leased after its inputs committed. This exercised graceful server restart with interrupted work, not a host power cut.

All four custom examples returned 50 with authenticated final artifact checksums. The Python dependent-task interruption also passed. Database tests rejected an incorrect sum, cross-job and undeclared dependencies, unauthorized placement, a wrong seeded count and read-after-completion. A damaged predecessor failed graph verification. Authentication, revocation, TLS identity, cancellation, expiry, replay, checkpoint fallback, Docker isolation and mixed-capability scheduling regressions passed.

### Checks

Use [the disposable setup](#reproduction), a supported race toolchain and local inspected image IDs in `GRID_TEST_SCIENTIFIC_IMAGE`, `GRID_TEST_RUNTIME_PYTHON_IMAGE`, `GRID_TEST_JAVA_IMAGE`, `GRID_TEST_NATIVE_IMAGE` and `GRID_TEST_IMAGE_ID`. The logs below are local ignored files under `.tools`. No credentials are required in source control.

```powershell
go test -race -count=1 -p 3 -timeout 200s -v ./internal/scheduler ./internal/postgres ./internal/workload/paralleljob ./internal/projectbundle ./internal/runtimeprofile ./internal/transport ./internal/sandbox -run '^(TestPhase67.*|TestPhase66ManifestGraph|TestPhase66ArtifactOutputs|TestPhase66ScientificGPUSelection|TestRuntimeHardAdmission|TestRuntimeCostsAndStability|TestRuntimeConcurrentDeterminism|TestWANCostAndCompatibility|TestRuntimeRegistryValidation|TestRuntimePlacementConsent|TestRuntimeConcurrentPlacement|TestRuntimeRecoverySimulationFallback|TestFencingSplitBrain|TestFencingDeadlineDuringCommit|TestGraphDamagedReceipt|TestGraphJoinLeaseLoss|TestPrivateWorker|TestOverlayProjectPeer|TestLANTransportRequiresWorkerCertificate|TestTailscaleTransportRequiresWorkerCertificate|TestRuntimeIsolationPolicy|TestRuntimeIsolationDocker|TestScientificIsolation)$'
go test -race -count=1 -timeout 360s -v ./cmd/controller -run '^(TestPhase66ApprovedProjectGraphs|TestWorkerAuthentication|TestRejectWrongCAAndServerName|TestStreamValidationAndRevocation|TestReportRequiresLeaseOwner|TestInputRechecksCancellationAfterRegistrationWait|TestRuntimeInventoryAuthorization)$'
go test -race -v -count=1 ./internal/postgres ./internal/scheduler -run '^Test(Phase67.*|RuntimeConcurrentPlacement|RuntimeCostsAndStability)$'
go test -v -count=1 -timeout 180s ./cmd/controller -run '^TestPhase67AdaptiveMatrix$'
go test -race -v -p 2 -count=1 -timeout 240s ./internal/scheduler ./internal/postgres ./cmd/controller -run '^(TestPhase67ConcurrentGraphsRestart|TestPhase67IsolatedGraphReceipts|TestPhase67MeasuredTailAndFairness|TestPhase67DeviceAndEdges|TestRuntimeConcurrentDeterminism|TestRuntimeConcurrentPlacement|TestRuntimeCostsAndStability)$'
go test -race -v -count=1 -timeout 240s ./cmd/controller -run '^TestPhase67ConcurrentGraphsRestart$'
go test -run '^$' -bench 'BenchmarkRuntimePlacement/completion_time|BenchmarkPhase67' -benchmem -benchtime=500ms -count=3 ./internal/scheduler ./internal/workload/paralleljob
go test -run '^Test(Phase67.*|Runtime.*|WANCostAndCompatibility)$' -bench 'BenchmarkRuntimePlacement/completion_time' -benchmem -benchtime=500ms -count=3 ./internal/scheduler
go vet ./...
go mod verify
gofmt -l cmd internal
git diff --check
```

The regression, project, matrix and claim runs passed (`p67-regression.log`, `p67-project.log`, `p67-matrix.log`, `p67-claims.log`). The first restart race run passed in 38.49 s. The strengthened test explicitly waited for overlap between both jobs. In the combined final run both outputs and all receipts verified, then Docker became unavailable to one test cache cleanup call (`p67-final-race.log`). That run failed. Checked the engine, removed only the new test tag after matching its image ID and creation time, and confirmed the original scientific image remained. The unchanged strengthened test passed separately in 62.25 s including cleanup (`p67-retry.log`). The reason for the transient Docker failure remains unconfirmed. Benchmark logs are `p67-before.log`, `p67-after.log` and `p67-scheduler-final.log`. Vet, module verification, formatting and diff checks passed. Removed the isolated Compose stack, its two test volumes and temporary credentials.

Physical LAN/WAN, heterogeneous physical machines, CUDA execution, ARM64, destructive crash testing and sustained load remain pending. The new API mode has no new Studio or CLI switch. Use explicit modes on those clients.

## Phase 66 parallel science and projects

Verified Phase 65 from `.tools/p65-e2e-race.log`, `.tools/p65-web-final.log` and its saved state. The Phase 65 native, Blender and browser cases were excluded from this phase's runs.

- Migration [037](../internal/postgres/migrations/037_parallel_compute.sql) adds scientific and custom project graphs on the existing queue. Matrix tasks compute independent output blocks. Integration tasks evaluate an ordered parameter sweep. Monte Carlo tasks use disjoint ranges of the same seeded counter stream. Aggregation uses all hits and the original total sample count. A replacement worker can restore a verified shard prefix.
- The optional `grid.json` plan binds dependencies, integer parameters, declared integer outputs, task retry ceilings and a fixed reducer. Python, Java, GCC and Clang keep their existing pinned images and isolation. The controller and each worker authorize the same package and plan. Completed predecessors remain durable when a custom task fails. An incomplete custom task restarts with its approved inputs.
- Workload Studio submits graphs and displays dependencies, per-task logs and the aggregate. The CLI supports `workload submit --parallel` and `workload status --graph`. The four example directories pack using the existing project packer. [Developer guide](PARALLEL_WORKLOADS.md) · [ADR 0053](adr/0053-parallel-compute.md)

### Same-host evidence

A Windows PC ran two separately enrolled in-process worker agents with simulated hardware reports, real Docker containers, mTLS, PostgreSQL, Redis and SeaweedFS. The disposable databases and object service were on loopback ports 19186, 19188 and 19187. No external computers participated.

| Workload | One task | Two local workers | Reference |
| --- | ---: | ---: | --- |
| Matrix, 3 × 3 by 3 × 2 | 3.35 s | 5.19 s | All six values matched an independent scalar implementation |
| Seeded Monte Carlo, 2,700,013 samples | 3.25 s | 4.36 s | Whole and split runs both counted 2,120,645 hits and estimated 3.141681169683257 |
| Three integration parameters | — | 6.16 s | The analytic integrals 9, 72 and 243 matched within absolute tolerance 1e-10 |

Matrix and Monte Carlo timings are individual observations with warm images from `.tools/p66-e2e.log`. The sweep time comes from the later race run. The first sweep assertion rejected normal floating-point round-off. Comparing with a tolerance resolved that failure. Under the race detector, the matrix took 3.49 s and 7.30 s and Monte Carlo took 3.47 s and 3.56 s. Timings include controller scheduling and aggregation. The small fixtures showed no speedup on this host.

Each custom runtime returned 50. The integration checked the final downloadable hash and confirmed dependent tasks began after their predecessors committed. The Python recovery case interrupted the dependent task after it entered the run stage. The other agent completed attempt two without repeating either committed predecessor. In the Monte Carlo recovery case, the worker stopped after a checkpoint commit and the replacement restored that prefix on its second attempt. Its final hit count matched the original.

### Verification commands

The local runs used a disposable cluster and pins in `GRID_TEST_IMAGE_ID`, `GRID_TEST_SCIENTIFIC_IMAGE`, `GRID_TEST_RUNTIME_PYTHON_IMAGE`, `GRID_TEST_JAVA_IMAGE`, and `GRID_TEST_NATIVE_IMAGE`.

```powershell
go test -count=1 ./... -run '^TestPhase66(ManifestGraph|ScientificGPUSelection|CLIParallelPaths|ArtifactOutputs)$'
go test -race -p 2 -count=1 -v -timeout 480s ./cmd/controller -run '^TestPhase66'
go test -race -count=1 -v ./internal/postgres -run '^TestPhase66MigrationAndAdmission$'
go test -race -p 1 -count=1 -v -timeout 220s ./cmd/controller -run '^TestPhase66ApprovedProjectGraphs$/^python$'
npm.cmd exec -w apps/web -- playwright test --grep 'Phase 66'
```

The targeted units passed graph validation, artifact output checks, CLI routes and opt-in GPU argument checks. The controller race run passed all seven scientific and project cases. The separate Python race run verified the declared file output through recovery and the authorized final download. The migration race test upgraded a schema containing a pending Phase 65 native graph, then checked idempotency, retry consent and premature dependency access. The browser case passed with mocked responses. Separate integration tests used the actual HTTP and gRPC interfaces. `npm.cmd run lint`, `npm.cmd run build`, `go vet ./...`, `gofmt -l cmd internal` and `git diff --check` passed. Unselected tests were excluded intentionally to reuse previous verification.

The four example ZIPs were packed and validated with the compiled `grid-project` tool in the ignored `.tools/phase66-examples/final/` directory. Removed the dedicated test containers, network and both disposable volumes after verification.

CUDA is experimental for the fixed matrix operation. It requires a compatible owner-approved scientific image containing CuPy and a specific locally selected NVIDIA device. Tests verified the isolated argument configuration, while device execution remains pending. No physical LAN or WAN cluster or ARM64 fleet was used. The bounded graphs support one runtime per approved package.

## Phase 65 distributed builds and rendering

Reviewed the recorded Phase 64 verification, including `.tools/p64-video.log` and `.tools/p64-integration.log`. They showed the prior video and image tests, reassignment, and whole-file fallback passing. Successful Phase 64 cases were excluded from the new regression runs.

- Migration [036](../internal/postgres/migrations/036_runtime_graphs.sql) adds native compilation and Blender graph types to the existing queue. Existing job types keep their submission paths. Upgrade the controller and workers together before using the new graph modes.
- C and C++ use one compile task per exact approved translation unit, followed by a link task and an optional isolated execution stage. The worker-local object cache includes the whole ZIP, toolchain, target and flags in its key. Changed headers cause a cache miss. Link-stage inputs are verified against committed, same-job predecessors at transfer and commitment.
- Blender uses the pinned runtime, the fixed headless runner and owner-approved CPU or experimental CUDA placement. Separate tasks cover frame ranges. The final task produces a deterministic ordered ZIP checked against the predecessor receipts. The default local CPU scene is the synthetic turntable. Workload Studio submits whole or distributed modes and shows node progress. Logs can be selected per task. Completed jobs use the final task for result downloads. [Operator guide](DISTRIBUTED_BUILD_RENDER.md) · [ADR 0052](adr/0052-distributed-build-render.md)
- Expired leases allow only unfinished nodes to be reassigned. Checkpointing already used by prior dataset DAGs remains available there. A compiler or Blender process that stops mid-node starts that unit or frame range again on retry. This phase adds no process checkpoint.

### Same-host verification and timing

Two independently enrolled in-process worker agents with simulated hardware profiles used real Docker containers, private mutual TLS, PostgreSQL, Redis and SeaweedFS on one Windows PC. The worker failure was simulated by stopping an agent after it acquired a task and reported its starting stage. Each case required two distinct active workers, verified reassignment at attempt two, and retrieved the final output through the authenticated artifact API. The C++ executable printed 32 and its downloaded checksum matched the receipt. The distributed Blender 3.4.1 archive matched the whole-render archive byte-for-byte and still matched after a worker stopped.

| Warm runtime fixture | One task | Distributed | One task / distributed |
| --- | ---: | ---: | ---: |
| Clang C++ dot product, two units and link | 4.97 s | 7.12 s | 0.70× |
| Blender CPU, four 48 × 48 frames, two ranges and archive | 4.98 s | 5.28 s | 0.94× |

These are single-run controller-to-completion samples from `.tools/p65-e2e-clean.log`. The runtime images were prepared before timing. The first native path used the existing whole-build invocation. The results include scheduling and execution through the controller, and exclude result download. Both tiny fixtures incurred more overhead as graphs. No physical scaling or speedup claim is supported.

The first Blender run found different ZIP serialization in the single and distributed paths. Canonical PNG and ZIP serialization resolved the byte-level discrepancy. The next integration run found integrity errors when lazy artifact publication used a bucket that had not been prepared by a dataset upload. Initializing the bucket before first publication and recreating the disposable fixture resolved the observed failure.

### Reproduce locally

Use the disposable environment described below with the dataset image plus approved native and Blender pins in `GRID_TEST_NATIVE_IMAGE` and `GRID_TEST_BLENDER_IMAGE`. This run used PostgreSQL 19176, S3 19177 and Redis 56379 on loopback. The Blender image was the explicitly approved disposable Docker build from `workloads/blender`, with local ID `sha256:27bf84c686258af2c1d88fc80d7c9f542c0efc21afc603a1672a86d591764830`. There was no host Blender installation.

```powershell
go test -count=1 -v ./cmd/controller ./internal/workload/renderjob -run '^(TestDistributedNativeGraph|TestDistributedBlenderGraph|TestFrameJoinCoverage)$'
go test -count=1 -v ./internal/sandbox -run '^TestNativeCompileUnitCache$'
go test -race -p 2 -count=1 -v ./internal/postgres ./internal/workload/renderjob ./internal/workload/nativejob -run '^(TestRenderGraphDependenciesAndReplay|TestFrameJoinCoverage)$'
go test -race -p 1 -count=1 -v -timeout 320s ./cmd/controller ./internal/sandbox -run '^(TestDistributedNativeGraph|TestDistributedBlenderGraph|TestNativeCompileUnitCache)$'
```

The GCC test successfully linked and ran a two-unit C program, reused the compiled object, rebuilt a corrupted cache entry, and rejected duplicate predecessors and a compiler failure. Graph tests rejected premature sink leasing, unfenced dependency retrieval and idempotency-key reuse across execution modes. Frame unit tests rejected missing, duplicate and damaged ranges.

### Final checks

- The targeted race runs passed both Docker integration cases, the native object-cache case, the frame coverage check and the PostgreSQL dependency and idempotency check. The native contract package had no matching tests in the PostgreSQL race command.
- `go test -p 3 -count=1 -timeout 480s -json ./... -skip 'Video|MP4|Segment|AdaptiveImage|ImageAdapters|ImageArchive|WANInterruptedTransfer|DistributedNativeGraph|DistributedBlenderGraph|NativeCompileUnitCache'` passed 37 packages. The controller package had one failing case, `TestWorkloadSpecificationAPI`. Its old fixture checked a seven-category catalog and depended on adapter order. The corrected test checks eight categories, unique adapter names and Blender's default disabled state. `go test -count=1 -v ./cmd/controller -run '^TestWorkloadSpecificationAPI$'` passed. Other controller cases in the run passed, including the synthetic application tree and existing C/C++ execution. There were 22 fixture-gated test skips, including optional runtimes, benchmark runs, and live browser tests. Eight packages had no matching tests. See `.tools/p65-regression.jsonl` and `.tools/p65-spec-api.log`.
- `npm.cmd run generate`, `npm.cmd ci --offline --no-audit --no-fund`, `npm.cmd run lint`, `npm.cmd run build`, `go vet ./...`, `gofmt -l cmd internal` and `git diff --check` passed. The first frontend formatting check caught a missing comma in the runtime labels. The first browser run found a missing specification version in the new mock response. After those corrections, `npm.cmd exec -w apps/web -- playwright test --grep-invert 'video|CSV equality'` passed 12 tests and skipped two live-cluster cases. The new browser case uses mocked API responses. It verifies separate submission keys for the two modes, per-task log selection, render task labels and final-task result download. The Go integration cases exercised the real HTTP and gRPC paths separately.
- Removed the dedicated verification stack, its two disposable volumes and its isolated network. The local Blender test image remains available for reproduction.

Before relying on this outside the demonstrated local scope, verify separate physical workers, ARM64, a supported physical CUDA device and representative baked `.blend` input. Benchmark larger workloads before picking a parallel default. No installer rebuild was needed during Phase 65.

## Phase 64 distributed media

- Verified Phase 63 before implementing the media changes with `go test -count=1 ./internal/application ./internal/postgres ./cmd/controller -run 'Graph|^TestTree|ExactJoin|^TestApplicationTree$'`. All three packages passed with the disposable cluster and the existing dataset image.
- Migration 035 enables approved CPU video resize and compression as a bounded application graph. The controller inspects MP4 sample tables and chooses one task or a graph with up to eight video-only ranges and one assembly. Assembly reads only verified committed predecessors under its own live lease. It remuxes them in order and stream-copies the original audio. The dashboard shows media metadata, per-task progress and the final artifact. [Video setup](VIDEO_WORKLOADS.md#distribute-a-resize-or-compression-job) · [ADR 0051](adr/0051-distributed-media.md)
- The adaptive image profile groups up to four images for resizes at 128 × 128 pixels or smaller. It checks current worker capacity and estimated transfer cost before planning. The existing dataset executor processes each complete image and checkpoints its receipt. Other image operations and larger outputs use one file per task. The ZIP writer uses source order and verifies every output.
- `go test -count=1 -v ./internal/sandbox ./internal/postgres -run '^Test(VideoShardDocker|GraphUpgrade)$'` passed. The FFmpeg cases resized and compressed the synthetic MP4, kept 36 frames, preserved one final audio track and rejected a truncated predecessor. The migration initially assumed a generated constraint name. The migration now finds the actual check constraint without modifying migration 034.
- The first `TestAdaptiveImageBatches` run passed with two local agents and Docker. Each held a different four-image task. Eight output images matched the expected pixels and order, and two downloads matched byte-for-byte. The initial video timing run hit an automatic single-task selection after observing transfer overhead. The explicit parallel trial made the comparison reproducible while retaining eligibility checks.
- The local `TestDistributedVideo` comparison used the same warm approved FFmpeg image and the same 127,077-byte, three-second H.264/AAC fixture. One task took 5.97 s and two segments plus assembly took 14.98 s. A separate run stopped one agent while both had active segments. The other agent reclaimed the segment and finished after 36.66 s, including lease expiry. The completed MP4 matched the published SHA-256, contained 36 frames at 160 × 90, and its decoded PCM matched the original audio byte-for-byte. Two independently enrolled local agents used real mTLS and Docker with simulated hardware profiles. A second measurement during the regression suite took 7.83 s for the whole file, 12.43 s for the parallel graph and 44.10 s for recovery. That run additionally verified frame order against an independent decode and the automatic one-task fallback after a worker stopped.

- `npm run generate`, `go vet ./...`, `gofmt -l cmd internal`, `git diff --check`, `npm run lint` and `npm run build` passed. The first dashboard build caught a metadata row that needed a tuple type. The first browser run found a missing upload status in the test fixture. The fixed `npm run test:web` run passed 13 tests, including adaptive video submission, assembly progress and final artifact selection. Three separately gated live-cluster browser cases were skipped.
- `go test -race -p 2 -count=1 -v ./internal/application ./internal/workload/videojob ./internal/postgres -run '^(TestAdaptive(ImagePartitions|VideoSegments)|TestMP4PlanningMetadata|TestSegmentCompleteness|TestVideoGraphPlanAndReplay)$'` passed. The database test checks graph replay after fleet changes, incompatible reuse of the idempotency key, and refusal to lease a premature assembly or retrieve its unfinished dependencies.

- `go test -p 3 -count=1 -timeout 420s -json ./...` had 35 passing packages and 25 fixture-gated skips. It passed `TestDistributedVideo`, `TestAdaptiveImageBatches`, `TestVideoWorkerEndToEnd`, `TestApplicationTree` and interrupted WAN transfer. Three cases initially failed. A legacy FFmpeg test completed all operations but cache cleanup reported Docker unavailable during concurrent testing. `go test -p 1 -count=1 -v ./internal/sandbox -run '^TestVideoDocker$'` passed separately, including cleanup. Two historical PostgreSQL fixtures called the current attempt writer before migration 034. Updated their shared fixture to start its legacy attempt using historical SQL and preserved the original assertions. `go test -count=1 -v ./internal/postgres -run '^(TestMonitorExistingJobUpgrade|TestRuntimeRecoveryUpgrade|TestVideoGraphPlanAndReplay)$'` passed all three cases. Removed the disposable test stack and its volumes. Fixture-gated skips include unrelated language runtimes, browser and native packaging integrations, and optional performance tests.

Use the disposable environment documented below and add `GRID_TEST_VIDEO_IMAGE` with the approved local FFmpeg image digest. The test image was `sha256:b9f25ccce69bd0b70a97efd7ab37bcd8fafe2005f48b6e37a04933e4838386ee` with FFmpeg 5.1.9. Reproduce the media tests and performance sample with the following commands.

```powershell
go test -count=1 -v ./internal/workload/videojob ./internal/sandbox -run 'Test(MP4PlanningMetadata|SegmentCompleteness|AdaptiveVideoSegments|VideoShardDocker)'
go test -count=1 -v ./cmd/controller -run '^(TestDistributedVideo|TestAdaptiveImageBatches)$'
```

This phase uses the locally prepared dataset and FFmpeg images. It adds no runtime dependency or image build requirement beyond the existing worker setup.

Automatic selection can fall back for insufficient eligible capacity, high transfer costs or unsuitable MP4 tables. Distributed attempts currently transfer the whole source to each worker to preserve inter-frame decode dependencies. Repeated source transfer, decoding and container startup can cost more than parallel encoding saves. Decoder validation can still reject a timeline and the existing whole-file mode remains available. Segments use CPU H.264 and at most 16 MiB of replicated input. Image batches retain the existing structured receipt limits. Physical multi-machine performance, device GPU modes and broader media formats remain unverified.

## Phase 63 starting point

Confirmed that the controller installer matches the release commit and removes all three known obsolete dashboard manifests and both empty directories. The local v0.2.5 controller and worker SHA-256 values match the [2.5 release report](PROTOTYPE_2_5_RELEASE_REPORT.md). The failed upgrade log predates the corrected installer. Reused the recorded passing final installer upgrade and uninstall evidence. Existing publication notes and unrelated report edits are preserved.

## Phase 63 implementation

- [Architecture and operator example](PROTOTYPE_3_ARCHITECTURE.md) and [ADR 0050](adr/0050-distributed-application-graphs.md). A compiled application definition creates an ordered graph. Submission pins the topology, manifest and retry ceilings. Existing task APIs expose progress, checkpoint status, cancellation and recovery.
- Authenticated `POST /v1/datasets/{id}/applications` accepts `grid.sum.v1`. Authenticated `GET /v1/jobs/{id}/application` returns a snapshot with edges, dependency waits, attempt counts, checksums and a final decimal sum on success. Standard result and artifact paths retain source-only aggregation.
- Migration 034, eligibility checks for regular and elastic assignment, parent-locked lease publication, verified intermediate inputs, result checks, cancellation propagation, checkpoint recovery and bounded retries. There is no second scheduling or ownership service.

## Local evidence

Windows development PC, disposable PostgreSQL 17, Redis and SeaweedFS on loopback. Tests used isolated schemas. The pinned local dataset image was `sha256:19b5d08e72ba5cccbec8eb58efe9fc8b2e0c8c550a64f738a9bd811cd114aa63`. Two worker agents ran in one Go test process with separate identities, mutual TLS connections and simulated hardware profiles. Tasks used real Docker containers. No second computer or live Tailscale peer participated.

- The initial targeted run exposed invalid ordering of odd leftover nodes, a test helper assuming line-count output for structured receipts, and a pre-028 upgrade fixture invoking current-schema admission. Sorted the carried ordinals, asserted structured progress directly and seeded the legacy build under its historical schema. The original upgrade assertions remain.
- `go test -v -count=1 ./internal/application ./internal/postgres ./cmd/controller -run 'Graph|^TestTree|ExactJoin|MonitorExistingJobUpgrade|^TestApplicationTree$'` passed after those fixes. The integration test required two different agents to hold running source leases at the first batch barrier. One stopped after durable publication. After recovery the surviving agent completed that task on attempt two with one restored batch. Every predecessor ended before the dependent claim. Four sources and three joins completed. The sink sum was 36 and the source summary reported eight records, sum 36 and exact mean 9/2. Unknown kinds, injected edges, invalid fan-in and unauthenticated submission were rejected.
- `go test -race -p 2 -count=1 -v ./internal/application ./internal/postgres -run 'Graph|^TestTree|ExactJoin|AdaptivePlacementConcurrent'` passed using MSYS2 UCRT64 GCC. Coverage includes concurrent join claims, malformed graphs, incompatible offers, idempotence, retry limits, stale results, cancellation, receipt corruption and schema upgrade. Corrupted inputs now fail the affected parent and leave the queue available for other jobs.

- `go test -race -count=1 -v ./cmd/controller -run '^TestApplicationTree$'` passed the complete synthetic graph including checkpoint recovery with real TLS and Docker under the race detector.
- A separate `go test -race -count=1 -v ./internal/postgres -run '^TestGraph'` passed all six graph cases, including a join that expired after starting. The test reset the database pool, reaped the attempt, compared the original and replacement input manifests, committed the replacement and rejected a delayed result from the original worker. Pool reset tests database reconnection. This graph case did not kill the controller process.
- `go test -p 3 -timeout 300s ./...` with the disposable cluster and dataset image passed 36 packages including the controller and worker. The PostgreSQL package had one failure. `TestUpgradeCompletedResults` stopped at schema 009 and called a reader that requires migration 034. The fixture now carries the same pre-009 successful rows forward through all migrations before verifying the original stable sorted output twice. `go test -count=1 -v ./internal/postgres -run '^TestUpgradeCompletedResults$'` passed.
- The complete affected package rerun `go test -count=1 -timeout 360s -v ./internal/postgres` passed 77 top-level tests and skipped only `TestPerformanceQueue`. The other 36 passing packages were not rebuilt for the fixture-only change. Removed the disposable `grid-p3-dag-test` containers, test volumes and network.
- `go vet ./...`, `go vet ./internal/postgres`, `gofmt -l cmd internal` and `git diff --check` passed. The documented PowerShell example parsed successfully. The Go integration test exercised the HTTP routes. The PowerShell example itself was not run against a user cluster.

### Reproduction

Use the [verification environment](../README.md#verification) with a dedicated disposable stack. Set `GRID_TEST_DATABASE_URL`, `GRID_TEST_CLUSTER=true`, `GRID_OBJECT_ADDR`, `GRID_OBJECT_ACCESS`, `GRID_OBJECT_SECRET`, `GRID_OBJECT_BUCKET`, `GRID_OBJECT_TLS=false` for loopback only and `GRID_TEST_IMAGE_ID` to the approved local dataset image ID. This run used loopback ports 19172 for PostgreSQL, 19173 for object storage and 56379 for Redis. Do not point test credentials at a user cluster. On Windows use a supported MinGW toolchain and `CGO_ENABLED=1` for race runs.

```powershell
go test -count=1 -v ./internal/application ./internal/postgres ./cmd/controller -run 'Graph|^TestTree|ExactJoin|^TestApplicationTree$'
```

## Boundaries and next prerequisites

Phase 63 verified bounded CSV sum trees. There is no user program decomposition, general multi-runtime pipeline, worker-to-worker service network, process migration or new approval pathway. Application-level progress counts nodes. Existing ETA is an approximation. A compromised authorized worker could return a plausible wrong source subtotal. Retention and administrative integrity of the authoritative database are required.

Before broader adoption, verify two consenting physical machines on LAN and an approved private overlay, measure overhead and test longer interruptions. Physical multi-computer operation, live WAN performance, and a full set of runtime images remain unverified. No speedup claim is made.
