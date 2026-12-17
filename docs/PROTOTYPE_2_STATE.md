# Prototype 2 state · 2026-12-16

Development branch `codex/prototype-2` started from clean `main` at `1933253`. [Architecture and local instructions](PROTOTYPE_2_ARCHITECTURE.md) · [Roadmap](PROTOTYPE_2_ROADMAP.md) · [Decision](adr/0026-signed-projects.md)

## Graphical approval workflow · 2026-12-17

[User guide](RUNTIME_APPROVALS.md) · [Trust boundary](adr/0046-runtime-reviews.md) · [Test evidence](PROJECT_STATE.md#graphical-runtime-approvals)

The operator can pin missing runtime profiles, review a validated manifest, request an exact invocation and revoke access. The desktop owner checks image compatibility, prepares a preloaded image and accepts or rejects the request. A separate start downloads and verifies any ZIP. Deployment requires updated binaries and migrations. The previous 0.2.1 installer remains unchanged.

## Phase 51 Windows onboarding

The [Windows worker 0.2.1](WINDOWS_WORKER.md) adds owner-guided setup and short-lived pairing. Optional runtime categories still require their own approvals. [Build, real local installation, loopback recovery and outstanding checks](PROJECT_STATE.md#phase-51--windows-worker-installation). Physical verification remains pending.

## Phase 49 integration and benchmark verification

Completed the [integration report](PROTOTYPE_2_TEST_REPORT.md) and [benchmark report](PROTOTYPE_2_BENCHMARKS.md) after inspecting the Phase 50 release evidence. Corrected the installer checksum and narrowed the tray, offline build and signed CSV documentation to their supported evidence. The configured Go suite passed 265 top-level tests with five optional performance skips. Both live browser harnesses ran and reported 11 cases. A focused race run passed five tests including both native toolchains and operator cancellation of a running Python job. The prior attempt at the new cancellation check failed because it matched serialized JSON as text. Parsing SSE event JSON resolved it.

Repeated each measured controller case three times. The scientific fixture's median was 1.334 s through the local sandbox and 3.487 s through the prepared loopback worker and controller. Simulated loss of the original scientific worker lease and a real controller restart produced a verified result in a median 14.114 s after shutdown began. The direct cold/warm build matrix verified three matching pairs per tool. [Reproduction commands and ranges](PROTOTYPE_2_BENCHMARKS.md#reproduce)

The report identifies remaining adapter, installer and platform coverage. Physical multi-computer verification remains pending for both prototypes, and native Linux and clean Windows install or upgrade need their own runs.

## Release review

The [release notes](PROTOTYPE_2_RELEASE_NOTES.md) describe local verification, experimental and disabled functionality, pending physical checks, deployment boundaries and known limits. The [local demo](PROTOTYPE_2_DEMO.md) verifies both the dataset and scientific result paths. The [example catalog](../examples/README.md) supplies reference inputs and expected outputs across the verified runtimes. The [Prototype 3 roadmap](PROTOTYPE_3_ROADMAP.md) is a design proposal.

### Release review verification

- Ran the demo setup and submission blocks with prebuilt binaries, preloaded images and a separate disposable PostgreSQL schema. Both local independent processes completed the networked demo. Dataset output was five lines across two partitions. The CLI verified the report containing `[17,39]`. Prepared ZIP fixtures with `grid-project pack` and verified all 13 hashes with `Get-FileHash -Algorithm SHA256`. Parsed the new PowerShell walkthrough and checked relative documentation paths.
- `npm ci`, `npm run lint`, `npm run build` and `npm run build:desktop` passed. With the installed Chromium set via `GRID_TEST_CHROMIUM`, `npm run test:desktop` passed four cases. `go test -p 1 -count=1 -v -timeout 5m ./cmd/controller -run '^Test(ConsoleBrowser|StudioBrowser)$'` ran two live controller harnesses and passed eleven browser cases on the fresh export.
- `cargo test --release --manifest-path apps/desktop/Cargo.toml` passed three tests. `npm run desktop -- build` with the [Windows GNU settings](DESKTOP.md#verified-windows-build) produced the local 0.2.0 NSIS installer. `powershell.exe -NoProfile -ExecutionPolicy Bypass -File apps/desktop/tests/windows-smoke.ps1 -Profile release` confirmed all native views load while participation stays stopped.

## Independent security and reliability audit

The [audit report](PROTOTYPE_2_SECURITY_AUDIT.md) documents six findings, fixes, tests and remaining risks. [ADR 0044](adr/0044-runtime-admission-audit.md) records the validation changes. The worker now checks local Python readiness before requesting dataset bytes, reconciles reserved containers during profile preparation and reads the desktop cache budget correctly. Runtime controls reject ambiguous fields. JAR validation streams dependency members, and program reports contain only selected metadata.

The configured suite recorded 258 passes and six skips, with a worker package build failure during concurrent edits. Fresh runs passed all 14 affected integrations, including all Go worker command tests and the built CLI, and all 35 selected race checks. The default repository run passed 141 tests with 129 skips. Across these runs 265 distinct Go tests passed. Five optional performance cases stayed skipped. Vet, module verification, Go build and the two browser harnesses passed. See [commands and verification limits](PROTOTYPE_2_SECURITY_AUDIT.md#test-evidence).

General-purpose participation stays off by default. Use explicitly approved private test workloads only. Review existing stored reports and rebuild the Windows installer with the corrected sidecar before distributing it. Production isolation, per-tenant authorization, image provenance, expiring invocation grants, native Linux and multi-host verification remain open.

## Prototype 2 desktop worker

- The Windows-first desktop worker uses the existing paired Go sidecar and private control pipe. Runtimes shows the owner allowlist, preparation status and cache usage. Owners can set the accounted limit and explicitly prepare or clean a profile while stopped. The Go cache validates the pinned image and controls Docker. [Desktop setup and Linux development](DESKTOP.md#runtime-setup) · [ADR 0043](adr/0043-desktop-runtime-controls.md)
- Starting requires a fresh choice of datasets alone or datasets plus one approved category. General-purpose permission expires when the worker stops. Revocation and local cancellation close the sidecar pipe and stop participation. The controller remains responsible for lease recovery and global cancellation.
- Overview shows live host utilization, the active task and its stage usage when sampled. Activity retains the last 50 local attempt summaries. GPU information is read-only, and GPU participation remains off. The Windows installer version is 0.2.0.

### Desktop worker verification

- `npm run lint`, `npm run build:desktop` and `npm run test:desktop` passed with the workspace dependencies and installed Chromium 1255 selected using `GRID_TEST_CHROMIUM`. The first browser invocation lacked the override and could not locate the default Chromium build. All four cases passed with the override. The new case checks preparation and cleanup confirmation, dataset-only defaults on restart, category revocation and local task cancellation.
- `npm run desktop -- build` produced the x64 NSIS 0.2.0 installer using the [Windows GNU toolchain settings](DESKTOP.md#verified-windows-build). SHA-256 is `684b99e14d1fe5f32fa53329aa93d0b8b87e0b4ecaa0f9dabd3fd56267e34767`. The initial debug build hit an access violation in the Tauri dependency build script. The optimized release build passed. `cargo test --release --manifest-path apps/desktop/Cargo.toml` passed three tests. `powershell.exe -NoProfile -ExecutionPolicy Bypass -File apps/desktop/tests/windows-smoke.ps1 -Profile release` opened all five views and confirmed the sidecar stayed stopped.
- `go vet ./...` and `go test -p 2 -count=1 -v ./...` passed. The latter recorded 134 passes and 129 opt-in or fixture skips. `go test -race -count=1 -v ./cmd/worker ./internal/worker -run 'Desktop|Observe|Monitor'` passed four checks and skipped the Docker fixture. The configured run `go test -p 1 -count=1 -v -timeout 150s ./cmd/controller ./cmd/worker -run '^TestDesktop(Agent|RuntimeDocker|RuntimeCategoryIsOptIn)$'` passed all three cases. It exercised a real Prototype 1 dataset through the private pipe and authenticated controller, and prepared and cleaned pinned Python 3.13.18 with local Docker. Runtime cache accounting changed from 44,212,845 bytes to zero after cleanup. The disposable Compose stack was taken down without deleting its volumes.
- `GOOS=linux CGO_ENABLED=0 go build -trimpath -o <output> ./cmd/worker` produced the Linux amd64 sidecar. Its `--desktop` runtime-status request ran over a private pipe in a network-disabled Linux container. Native Linux desktop and tray operation, Windows install and upgrade, and the distribution payload and advisory checks remain pending. The Windows build is a local test installer. No physical multi-device run or general-purpose desktop job was executed end to end.

## Prototype 2 web console

- [Console guide](PROTOTYPE_2_ARCHITECTURE.md#web-console) · [ADR 0042](adr/0042-runtime-console.md). The existing static Next.js console keeps the dataset pages, navigation, operator session and loopback transport. Studio discovers enabled adapters, accepts project ZIPs and approved media, checks Python entry points and input hashes, shows approved resource limits and submits with an idempotency key. The signed CSV option accepts dataset admission requirements. General-purpose requests keep the approved limits and use one attempt.
- Runtime registry compares pinned images, versions, architecture and prepared invocations with paged worker reports. Workers shows hardware, GPU inventory when present, owner limits and runtime cache information. Scheduler insights shows recorded placement, exclusion counts, cache hints and estimated time components. These observations do not authorize assignments.
- Workload details links to the execution monitor and artifact explorer. The monitor uses the existing task event cursor and bounded replay, stage filters, usage samples, ETA, recovery history and confirmed cancellation. Downloads use authenticated task-scoped manifests and verify length and SHA-256 before saving.
- Limitations include cluster-wide operator permissions, first-page dataset selection, local worker preparation and one runtime task per job. The browser buffers a managed download up to 64 MiB. No remote shell, owner policy changes or GPU dispatch. A browser ZIP upload does not install a project. Live telemetry, ETA, scheduling evidence and retained logs depend on backend observations.

### Console verification

Windows amd64 with local Chromium, Docker Desktop Linux containers and the disposable `grid-p2-regression` Compose services. Reused the installed lockfile dependencies. No separate physical workers participated.

- `npm run lint` and `npm run build` passed. `npm run test:web` with `GRID_TEST_CHROMIUM` pointing to the installed Chromium 1255 headless shell passed nine tests. Two harness-only cases skipped in that standalone invocation. Fixture coverage includes mobile form width, package and entry-point mismatch, signed CSV admission, idempotent retry, expired inventory, streaming and recovery, cancellation, corrupt bytes and denied downloads.
- `go vet ./...` passed. `go test -p 2 -count=1 -v ./...` passed 132 top-level tests with 128 skips for unavailable or opt-in fixtures. This run preceded the additional projection test. `go test -race -count=1 -v ./internal/controller` passed all ten tests including authorization and approval redaction. `gofmt -l cmd internal` and `git diff --check` were clean.
- Initial failures included a local variable shadowing the Go process package in the new browser harness, Playwright looking for absent Chromium build 1248, two ambiguous Next.js alert locators and a runtime selection timeout. Corrected the import, supplied the installed browser path, scoped assertions to main content and located the runtime by combobox role. No security or execution checks were disabled.

- With disposable PostgreSQL, Redis, S3-compatible storage, reviewed dataset, Python and scientific images and `GRID_TEST_WEB=true`, `go test -p 1 -count=1 -timeout 300s -v ./cmd/controller -run '^Test(SignedProject|ConsoleBrowser|StudioBrowser|ConsoleAccessAndEvents|RuntimeInventoryAuthorization|PythonAdapter|WorkloadSpecificationAPI)$'` passed seven of seven. The dataset harness passed ten browser cases, skipping the scientific case that requires its own controller. The separate scientific harness passed that case. Together they covered 11 distinct browser cases. Real dataset processing returned three lines. Studio submitted matrix multiplication to an enrolled Go worker with fixture hardware readings and an isolated Linux runtime, observed completion, verified the result download contained [17, 39] and displayed placement costs. Other adapters were not run end to end through the browser. Stopped the disposable stack without volume deletion and returned Docker Desktop to its previous stopped state.
- Next verification should cover browser submission of all remaining adapters and permission, reconnect and transfer behavior across consenting physical hosts.

## Operator command-line interface

- `cmd/grid` uses the existing operator HTTP API for authentication, cluster and worker status, runtime inventory, versioned workload submission, status, cancellation, live execution events and verified artifact downloads. Local packaging shares the archive validator used by `grid-project pack`. The original gRPC dataset commands are still available. [CLI commands and examples](CLI.md) · [ADR 0041](adr/0041-operator-cli.md)
- Profiles store controller origins. Windows uses current-user DPAPI and Linux uses Secret Service through `secret-tool`. Headless use can inject `GRID_TOKEN`. The CLI checks the token before saving it, requires normal HTTPS certificate verification for remote origins and rejects HTTP redirects. Downloads verify length and SHA-256 before publishing to a new path. The destination filesystem needs hard-link support.
- `go test -race -count=1 -v ./cmd/grid ./cmd/grid-project ./internal/projectbundle` passed. The Windows DPAPI lifecycle test exercised authorization failure, origin binding and logout. Loopback HTTP tests exercised command routing, idempotency headers, log resume, artifact integrity and no-overwrite behavior.
- Built both amd64 binaries with `CGO_ENABLED=0` and `go build -trimpath -o <output> ./cmd/grid`. Windows help ran on the host. Linux help and all three portable CLI tests ran inside a network-disabled Docker Linux container. The first Linux test invocation passed a malformed PowerShell native argument. Rerunning with the quoted argument `'-test.v=true'` passed. Linux desktop keyring integration remains unverified.
- With a built Windows binary in `GRID_TEST_CLI_BIN` and a disposable PostgreSQL schema, `go test -race -p 1 -count=1 -v -timeout 120s ./cmd/controller -run '^TestOperatorCLI$'` passed against the actual controller. It covered authorization, cluster status, worker and runtime listing, idempotent submission, status and cancellation. The running workload log and artifact failure cases used HTTP fixtures. Physical hosts were outside this round of verification.
- `go vet ./...` and `go test -p 2 -count=1 -v ./...` passed. The default suite configuration recorded 132 passes and 127 skips for tests requiring configured services, browser, images or other opt-ins. The separate CLI integration run supplied its prerequisites. `gofmt -w cmd internal`, `gofmt -l cmd internal` and `git diff --check` passed. The disposable Compose project was shut down without deleting volumes.

## General-purpose workload recovery

- [Recovery guide](RUNTIME_RECOVERY.md) · [ADR 0040](adr/0040-runtime-recovery.md). The workload API derives four effective recovery classes. Private runtime jobs default to one attempt. Additional attempts require explicit `retry.max_attempts` and `retry.side_effect_free: true`. The legacy Python endpoint uses `policy`. An owner must separately approve the exact image, project and eligible worker group. The controller and database enforce the budget even on worker loss. Dataset and signed CSV defaults are unchanged.
- Migration 030 stores synchronous, attempt-scoped stages independently of log retention. Read `runtime_stages` on authenticated task responses. Preparation and inputs are revalidated on reassignment. A fresh lease is required to fetch managed data. The existing scheduler selects compatible workers and the recovery queue holds work while none qualify.
- A verified, successful offline build saves the artifact in the immutable attempt receipt. The existing recovery sweep promotes that checkpoint without another worker. An interrupted build before that commit needs an authorized retry and may benefit from the existing worker-local verified cache. Other compiled workloads repeat compilation and execution. Staged media still publishes through the fenced transaction. Small download manifests still materialize on demand.
- Long seeded Monte Carlo jobs support versioned, checksummed application state in PostgreSQL. The worker saves integer counts every 524,288 samples when recoverable. The controller checks the new interval, pins the largest valid compatible prefix during claim and checks the tail on resumed completion. Checkpoints contain no process memory. Worker execution can repeat. Only one successful result per task can commit.
- **Upgrade** Drain existing work, stop older controllers and upgrade controller and workers together. Older runtime jobs have no explicit safety declaration. Already queued runtime retries fail with reason `retry_not_authorized`. An outstanding lease can finish. No historical stages are invented. Review outstanding jobs and reconcile external effects before manual resubmission.

### Runtime recovery verification

Local Windows amd64 with Docker Desktop Linux containers. Used `docker compose --env-file .tools/perf28/stack.env -p grid-p2-regression up -d --wait --wait-timeout 180`, disposable PostgreSQL schemas, Redis, S3-compatible storage, reviewed local images, Chromium and archived benchmark verification. The first scientific peer was an enrolled scripted client. After controller shutdown and restart, an independently enrolled Go agent executed the remainder in NumPy. Its second attempt restored 524,288 samples and produced 1,235,397 hits in 1,572,865 samples, matching a scalar reference. The interrupted input test used two scripted mTLS peers with real storage. The build fault injection used PostgreSQL and simulated capability reports. The separate cold and warm build tests ran real Docker containers.

- `go test -p 1 -count=1 -v -timeout 180s ./internal/postgres ./cmd/controller -run '^Test(MonitorExistingJobUpgrade|Build|Scientific|RuntimeConcurrentPlacement|ProjectRetry)'` passed seven tests.
- `go test -p 1 -count=1 -v -timeout 120s ./internal/postgres -run '^TestRuntimeRecovery'` initially passed two cases and failed the fallback fixture. The test omitted the third complete interval before a one-sample tail. Added that checkpoint without relaxing validation. `go test -p 1 -count=1 -v -timeout 180s ./internal/postgres ./cmd/controller -run '^Test(RuntimeRecovery|ScientificRecovery)'` passed all four cases.
- `go test -p 2 -count=1 -v -timeout 600s ./...` passed 248 top-level cases and all five browser checks. Four optional performance cases skipped, covering partition sizing, sort scaling, stages and queue contention. One failure in `TestRuntimeRecoveryUpgrade` came from trying to rewrite a running job in test setup. PostgreSQL rejected the invalid state transition. The fixture now writes the legacy policy at submission. `go test -p 1 -count=1 -v -timeout 120s ./internal/postgres ./cmd/controller -run '^TestRuntimeRecovery(Upgrade|InterruptedInput)$'` passed both cases.
- `go test -race -p 1 -count=1 -v -timeout 300s ./internal/postgres ./cmd/controller ./internal/worker -run '^Test(RuntimeRecovery|ScientificRecovery|BatchCheckpoint|RecoveryCompeting|RecoveryMultiple|RecoveryManaged|ElasticConcurrentRecovery|Fencing|ProjectRetry|QueueCrashRecovery|AutomaticRecoveryAfterTransportLoss|RestartPreservesExecution|BuildWorkerEndToEnd|Artifact|ScientificWorkerRejects|WorkerRejects)'` passed 26 tests. It used the earlier migration fixture and saw the same failure. No race was reported.

- After correcting the fixture, adding the database retry guard, checking the legacy Python endpoint and aligning ETA budgets, `go test -p 1 -count=1 -v -timeout 360s ./internal/postgres ./internal/worker ./internal/controller` passed 95 top-level tests. Only `TestPerformanceQueue` skipped. The full repository run preceded these changes.
- `go test -race -p 1 -count=1 -v -timeout 240s ./internal/postgres ./cmd/controller ./internal/worker -run '^Test(RuntimeRecovery|ScientificRecovery|ProjectRetry|RecoveryCompeting|AutomaticRecoveryAfterTransportLoss|ScientificWorkerRejects|BatchCheckpointFallback|ETASimulation|ETARecovery)'` passed all 12 selected tests without skips. This included the corrected migration, rejection of an unauthorized database retry, interrupted build recovery, corrupt checkpoint fallback, interrupted S3 input and controller restart.
- `npm.cmd run generate`, `node_modules/.bin/buf.cmd lint`, `gofmt -w cmd internal`, `gofmt -l cmd internal`, `git diff --check`, `go vet ./...`, `go vet -p 2 ./...`, `go build -p 2 ./...` and the same build with `GOOS=linux GOARCH=amd64 CGO_ENABLED=0` passed. Took the disposable Compose project down without removing volumes.

**Limits and next checks.** Application checkpointing applies to managed batch operations and the specific Monte Carlo counter stream. Owner-side runtime preparation requires consent. No automatic dependency installation, intermediate executable transfer, process snapshot or exactly-once execution guarantee. Test physical worker loss, native Linux, controller database failover and long-run journal growth before deployment. Measure RPC and scalar verification costs under load.

## General-purpose workload artifacts

- Migration 029 adds task-scoped, versioned manifests and quota reservations in PostgreSQL. The authenticated operator API lists artifacts by job and task, serves SHA-256-verified attachments and returns 404 for mismatched IDs. Binaries, JARs, build packages, generated files, processed media, numerical results, reports and logs have separate manifest entries. Object keys stay private.
- Video uses the existing authenticated worker upload. Its manifest publishes atomically with the fenced result. The controller materializes other artifacts from verified receipts on the first artifact request. Concurrent publications use distinct staging prefixes. The controller serves the single accepted manifest. Existing receipt and dataset APIs are preserved.
- The default managed quota is 2 GiB per schema and includes staging bytes. Default expiry is seven days from publication. Cleanup removes objects and incomplete uploads, retries failures and leaves an expiry tombstone. Legacy media and PostgreSQL receipts have independent retention. Logs are a bounded snapshot, and downloads use temporary disk for whole-object verification. [Operator guide](ARTIFACTS.md) · [ADR 0039](adr/0039-workload-artifacts.md)

### Workload artifact verification

Windows amd64, Docker Desktop Linux containers, local PostgreSQL and S3-compatible storage. Tests used disposable schemas. No physical multi-host run.

- `go test -race -p 1 -count=1 -v -timeout 180s ./cmd/controller -run '^Test(PythonAdapter|VideoWorkerEndToEnd)$'` passed both tests. Python verified manifest replay, report, redacted logs and generated output. FFmpeg verified multi-chunk media integrity, denied unauthenticated and mismatched job/task reads, rejected stored corruption and rejected a stale worker upload.
- `go test -race -p 1 -count=1 -v -timeout 180s ./internal/postgres ./cmd/controller -run '^Test(Artifact|VideoWorkerEndToEnd|MonitorExistingJobUpgrade)'` passed four tests, including concurrent quota reservations, failed cleanup and retry, publication races, corrupt receipt rejection, migration from 027 and real media expiry and deletion.
- `go test -race -count=1 ./internal/controller -run '^TestArtifactSourceKinds$'` passed the binary, JAR, build and numerical manifest cases. `go vet ./...`, `go build ./...`, the Linux amd64 cross-build of `./cmd/controller ./cmd/worker`, formatting and `git diff --check` passed.
- `go test -p 2 -count=1 -timeout 600s -v ./...` completed with 242 top-level passes, four optional benchmark skips and one failure. `TestRestartPreservesExecution` reached its test-side deadline while claiming ordinary dataset work before restart. The artifact integration cases passed. The failed restart case passed on its own under `go test -race -count=1 -v ./cmd/controller -run '^TestRestartPreservesExecution$'`. The serialized controller rerun `go test -p 1 -count=1 -v -timeout 420s ./cmd/controller` passed 48 tests with three optional performance skips. It included five passing browser tests.

Deploy migration 029 with the normal controller startup. Use the same quota settings on all controllers that share one schema. Sustained quota pressure, rapid object storage interruption, native Linux and physical tests remain pending.

## Live execution monitoring

- [Operator guide and limits](EXECUTION_MONITORING.md) · [ADR 0038](adr/0038-execution-monitoring.md). The console follows one private runtime job and task over bearer-authenticated Server-Sent Events. It reconnects with a cursor, handles gaps and duplicates, renders untrusted output as text, and offers confirmed cancellation. Dataset and signed CSV journals remain separate.
- Added bounded runner output, compiler and build diagnostics, dependency checks, stage changes, measured cgroup CPU and RAM samples, exit status, video progress and classified failures. Fenced mTLS Report batches have a per-attempt sequence. PostgreSQL migration 028 records task-wide sequence numbers and lifecycle transitions. Live history is limited to 256 events and 24 hours per task. Existing task receipts and artifacts have separate retention.
- Fixed reuse of earlier job logs in warm build receipts. The cache preserves the verified artifact and discards its logs. New agents redact bounded receipt logs and event lines. The event API is read-only for operators and provides no worker read or shell channel. The existing operator can see all tasks. Redaction can miss encoded values. Keep secrets out of inputs. Output can be truncated or lost during disconnection.

### Execution monitoring verification

Windows amd64 with local Docker Desktop Linux containers, loopback controllers, enrolled Go agents and disposable PostgreSQL schemas, Redis and object storage. The full run enabled the local runtime images, Playwright/Chromium and archived verification fixtures. No physical remote machines participated.

- `npm.cmd run generate`, `node_modules/.bin/buf.cmd lint`, `npm.cmd run lint` and `npm.cmd run build` passed. `node_modules/.bin/playwright.cmd test --config apps/web/playwright.config.ts runtime.spec.ts` passed against a simulated disconnect. The full controller suite ran all five browser tests, including real dataset execution and the simulated runtime stream.
- `gofmt -w cmd internal`, `gofmt -l cmd internal`, `git diff --check`, `go vet ./...`, `go build ./...` and `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./cmd/controller ./cmd/worker` passed. Linux was cross-compiled only.
- `go test -p 1 -count=1 -v -timeout 600s ./internal/sandbox` passed 23 top-level cases. The first focused `go test -p 1 -v -count=1 ./cmd/controller -run '^TestPythonAdapter$'` failed an assertion that the very first reconnect frame must be a new event. A valid snapshot repeated the existing cursor. The corrected assertion verifies every numbered execution record in order while allowing snapshots.
- `go test -race -p 1 -count=1 -v ./internal/postgres ./cmd/controller -run '^Test(ExecutionStream|PythonAdapter)'` passed three top-level tests. A Python process emitted stdout while still running. A different enrolled worker with the exact task proof was denied. Reconnect delivered redacted stderr, usage, exit code 7 and terminal state. Missing authorization, a wrong job ID and invalid cursors were rejected.
- `go test -count=1 -v -p 2 -timeout 600s ./...` passed 237 top-level tests with no failures. Four optional tests were skipped, `TestPerformancePartitionSizing`, `TestPerformanceSortScaling`, `TestPerformanceStages` and `TestPerformanceQueue`. The suite covered the six runtime adapter families, cold and warm build log isolation and existing Prototype 1 behavior.
- `go test -race -p 1 -count=1 -v -timeout 180s ./internal/monitor ./internal/sandbox ./internal/worker ./internal/controller ./internal/postgres -run '^Test(Monitor|ExecutionStream|VideoUpgrade)'` passed ten tests, including additional tests added during the full run. Covered fragmented output, control characters, message limits, lost acknowledgements, blocked sender cancellation, concurrent readers, duplicate writes, conflicting sequences, cancellation races, expiry cleanup, monotonic video progress and migration from 027 with a running job.
- `go test -p 1 -race -count=1 -v ./cmd/controller -run '^TestMonitorRestartAndOperatorCancel$'` passed with an active SSE reader across shutdown, restart, resume and cancellation. `go test -race -p 1 -count=1 -v -timeout 200s ./internal/sandbox -run '^TestJavaDocker$'` passed the additional stage-specific monitoring assertions for Java compiler errors, missing main and runtime exceptions, alongside the approved JAR, timeout and cancellation checks.

**Next checks.** Drain and upgrade controller, agents and console together. Measure sustained subscription load, disk growth, recovery over private Wi-Fi, redaction quality on reviewed projects and native Linux behavior. Owner-only preparation before a job has a lease stays local. Long-running builds and scientific calls do not expose invented progress percentages. Multiple independent operator roles remain outside this private prototype.

## Runtime-aware scheduling

- [Deployment and cost model](RUNTIME_SCHEDULING.md) · [ADR 0037](adr/0037-runtime-placement.md). Python, native compilation, Java, offline builds, video and scientific jobs can name up to 16 specific consenting workers. The original single-worker approval hash is preserved when the new fields are omitted. Controller and workers need matching registry pins, version, local approval and fresh inventory. The worker reports native image architecture, verified project size, prepared dependency count and build cache evidence. No project upload, automatic installation or new network service is required for discovery.
- PostgreSQL checks placement eligibility on claim and persists the selected strategy, exclusion counts, capacity, cache evidence, historical sample count, estimated phase durations and reason with the fenced attempt. Preparation, transfer, compute, result delivery and reliability enter the estimate. Only matching successful invocations in the recent history and matching cache class contribute to service time. Pending preferences have cooldown and gain thresholds under the default strategy. Waiting eligible workers take precedence. A preference never transfers ownership.
- Dataset and signed CSV work retain the prior scheduling path. A missing runtime cannot block eligible dataset work behind jobs with the same approval. No schema migration was needed. Drain and upgrade controller and agents together for runtime jobs. Older agents lack the new eligibility evidence.

### Runtime scheduler verification

Windows amd64, Intel Core i5-12450HX, Go 1.27.5, Docker Desktop Linux containers and disposable loopback PostgreSQL, Redis and object storage. Enabled local image, browser and archived benchmark verification fixtures. Controller tests used enrolled in-process Go workers, inspected Docker images and controlled hardware samples. PostgreSQL contention tests used synthetic worker registrations. No physical multi-device timing was collected.

| Check | Evidence |
| --- | --- |
| `npm.cmd run generate`, `node_modules/.bin/buf.cmd lint`, `gofmt -w cmd internal`, `gofmt -l cmd internal`, `git diff --check`, `go vet ./...`, `go build ./...` | Passed. No Go files listed by the formatting check. |
| `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./cmd/controller ./cmd/worker` | Cross-build passed. Native Linux execution pending. |
| `go test -p 2 -count=1 -timeout 200s -v ./internal/postgres ./cmd/controller -run '^Test(RuntimeConcurrent\|Scientific\|Build\|Video\|Native\|Python\|Java)'` | Ten passed. Fixed an ambiguous test query by qualifying the pending route worker ID. |
| `go test -count=5 ./internal/postgres ./internal/scheduler -run '^TestRuntime(Hard\|Costs\|Concurrent)'` | Passed five times after correcting the gain fixture and accounting for an empty `SKIP LOCKED` round. The test requires exactly one winner across the contended round and the next uncontended poll. |
| `go test -race -p 2 -count=1 -timeout 260s -v ./internal/scheduler ./internal/runtimeprofile ./internal/postgres ./internal/worker -run '^Test(Runtime\|Scientific\|WorkerRejects\|Eligibility\|Deterministic\|Fairness\|Elastic\|Concurrent)'` | 24 top-level passes, no skips. |
| `go test -p 2 -count=1 -timeout 510s -v ./...` | Initial full run had 228 top-level passes, two failures in `cmd/controller` and four optional skips. `TestRuntimePreparationAndAgentReport` exposed a missing image architecture on preparation. Preparation and discovery now share a capability constructor. `TestPythonAdapter` hit a controller startup failure and could not confirm container cleanup. The cause of that transient failure is uncertain. Verified and removed the leftover test-only Docker tag. |
| `go test -p 1 -count=1 -timeout 240s -v ./cmd/controller ./internal/sandbox -run '^Test(PythonAdapter\|Runtime\|BuildWorkerEndToEnd\|ScientificWorkerEndToEnd\|ScientificDocker\|WorkerRuntime)'` | All 11 passed after the fix, including both earlier failures. |
| `go test -race -p 1 -count=1 -timeout 240s -v ./cmd/controller -run '^Test(BuildWorkerEndToEnd\|ScientificWorkerEndToEnd\|PythonAdapter\|RuntimePreparationAndAgentReport)$'` | All four passed. The build case checked one cold and two warm jobs with persisted history. Science ran on an additional approved worker. |
| `go test -race -p 1 -count=3 -v ./internal/postgres -run '^TestRuntime(Blocked\|Concurrent)'` | Both cases passed three times. Twelve concurrent polls competed for one lease. Re-registration, wrong version, stale inventory and recovery were checked. Nine blocked higher-priority builds still allowed an ordinary dataset lease. |
| `go test -p 1 -count=1 -timeout 510s -v ./cmd/controller` | 47 passed and three optional performance tests skipped in 149.030 s. Both previously failing cases passed again. |

The optional `TestPerformancePartitionSizing`, `TestPerformanceSortScaling`, `TestPerformanceStages` and `TestPerformanceQueue` were skipped. Follow-up checks targeted affected packages. The full repository suite was not repeated after the fix.

### Scheduling strategy comparison

`go test -run '^$' -bench '^BenchmarkRuntime(Placement|Trace)$' -benchmem -benchtime=300ms -count=3 ./internal/scheduler` passed. The second column reports median wall time per Go policy call across three runs with 16 synthetic candidates. Each used 34 allocations and approximately 4,226 bytes. Concurrent test activity can affect these timings. They exclude SQL, RPC and execution. The remaining columns are model outputs or simulation.

| Strategy | Measured µs per decision | Predicted seconds for one build | Simulated seconds for 48 jobs | Simulated build hits out of 12 |
| --- | ---: | ---: | ---: | ---: |
| Round Robin | 29.362 | 18.07 | 143.2 | 4 |
| Least Loaded | 37.491 | 18.07 | 173.4 | 3 |
| Weighted Resource-Aware | 43.393 | 0.382 | 113.6 | 12 |
| Estimated Completion Time | 38.188 | 0.382 | 81.6 | 12 |

The serial trace replays Node builds, science, Python and Java across three synthetic workers. It uses fixed per-class service observations independent of the prediction formula and changes the offered approval between jobs. Completion Time selected the fastest combination in this fixture. These results do not establish physical cluster speedup or parallel efficiency.

**Remaining validation.** Test on multiple consenting Windows and Linux devices with different CPU, memory and network capacity. Compare estimates with measured delivery times and calibrate the priors. Each worker offers one invocation approval at a time. Storage observations provide no reservation. Transfer estimates reuse inbound rates for retrieval. Strict job priority can delay lower priorities. No live lease migration or change to dataset ETA was introduced.

## Approved scientific computing

- Added the opt-in `grid.scientific.v1` workload and migration 027. One approved worker runs an entire matrix product, definite integral, descriptive statistics calculation, linear solve, seeded Monte Carlo π estimate or bounded convex quadratic optimization. The configuration contains the numeric input. [Setup, reference values and commands](SCIENTIFIC_WORKLOADS.md) · [ADR 0036](adr/0036-scientific-adapter.md)
- Pinned Linux Python image, hash-locked NumPy and SciPy wheels, local owner preparation and matching controller and worker approvals. Older NumPy-only cache entries require reapproval. The adapter uses the existing private mTLS channel, scheduler, timeout, cancellation and PostgreSQL attempt fence. The worker runs an embedded program with numeric JSON on stdin, one PID, single-threaded BLAS, CPU and memory limits, a read-only root, no host files and no external network.
- The operator retrieves a bounded structured result from `GET /v1/tasks/{id}/result`. The worker and controller check numerical results against the operation. The scalar Monte Carlo test independently checks the seeded sample stream. Commit checks the count range and estimate consistency without rerunning the simulation. These checks assume trusted hosts. A dishonest worker could still report a fabricated consistent count.

### Scientific verification

Built with `docker build -t grid-scientific:dev workloads/scientific`. The test image ID was `sha256:a208032b1dc2258ef1022577a62aa8bacdad26a911c99f69083cbf409d823f58`, with runtime version `2.3.5+scipy1.16.3`. The local benchmark used Windows amd64, Docker Desktop Linux containers, Intel Core i5-12450HX, Go 1.27.5, a one-core quota and 512 MiB. Each entry is the arithmetic mean of three timed runs of `Scientific.Execute`. The benchmark includes a fresh container, Python imports, validation and cleanup. Runtime preparation, controller, queue and network latency are excluded.

| Benchmark example | ms per invocation | Docker correctness check |
| --- | ---: | --- |
| 2×3 times 3×2 | 882.23 | 58, 64, 139, 154 |
| Integral of sine from 0 to π | 1,267.64 | 2 |
| Four-value statistics | 877.40 | Mean 2.5, population variance 1.25, median 2.5, range 1–4 |
| 2×2 linear solve | 930.42 | 2, 3 |
| 1,000,000 samples with seed 42 | 880.18 | 785,189 hits, estimate 3.140756, byte-identical replay |
| Quadratic minimum | 1,253.76 | x = 2, minimum = 1 |

- `go test -count=1 -timeout 180s -run '^$' -bench '^BenchmarkScientificDocker$' -benchtime=3x ./internal/sandbox` passed. These are small local examples. The measurements provide no distributed speedup estimate.
- `go test -count=1 -v ./internal/sandbox -run '^TestScientific'` and `go test -p 1 -count=1 -timeout 180s -v ./internal/config ./internal/postgres ./cmd/controller -run '^TestScientific'` passed. The real loopback controller and enrolled Go agent returned the expected matrix result [17, 39]. PostgreSQL accepted an upgrade from migration 026 with an existing video row, enforced submission replay and rejected pre-start, incorrect, conflicting, checkpoint and stale-fence results. `go test ./internal/workload/sciencejob` and `go test -count=1 -v ./internal/worker -run '^TestScientific'` passed.
- A malformed Go regex literal blocked the first compile. Corrected it and reran `go test -run '^$' ./...` successfully. `gofmt -w cmd internal`, `gofmt -l cmd internal`, `go vet ./...`, `go build ./...` and the Linux amd64 cross-build `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./cmd/controller ./cmd/worker` passed. All five PowerShell blocks in the guide parsed successfully.
- `go test -p 2 -count=1 -timeout 510s -v ./...` passed 224 top-level tests with the disposable stack, prepared images, browser and archived report verification. Four optional performance probes skipped (`TestPerformancePartitionSizing`, `TestPerformanceSortScaling`, `TestPerformanceStages`, `TestPerformanceQueue`). No failures. After starting the suite, added a worker substitution test and expanded the controller test to exercise runtime discovery and operation override rejection. The final focused run `go test -race -p 1 -count=1 -timeout 260s -v ./internal/workload/sciencejob ./internal/config ./internal/worker ./internal/postgres ./internal/sandbox ./cmd/controller -run '^TestScientific'` passed all eight top-level scientific tests with no skips. `git diff --check` passed.
- The test stack used `docker compose --env-file .tools/perf28/stack.env -p grid-p2-regression up -d --wait --wait-timeout 180` and `docker compose --env-file .tools/perf28/stack.env -p grid-p2-regression down --timeout 60`. No runtime probe containers remained. Volumes were retained and Docker Desktop was returned to its stopped state.

**Limits and next checks.** The 8 KiB approval and 32 KiB result cap target small calculations. Each retry restarts the whole task on the named worker. Scientific work has no arbitrary code, automatic partitioning, checkpoint migration or GPU path. The tested controller and agent ran on one Windows machine. Native Linux, physical multi-host execution, heterogeneous performance and independent resource enforcement checks on other hosts remain pending.

## Approved FFmpeg workloads

- Added `grid.video.v1` for format conversion, resolution conversion, compression, audio extraction, thumbnail generation and frame extraction. An exact source digest, typed operation, named worker, approved local FFmpeg image, tool version, deadline and limits identify the invocation.
- A whole-file task stages and hashes its MP4 input before a non-root, CPU-only Linux container validates and processes it. Artifact metadata and progress use the existing registration, lease and attempt fence. The controller verifies streamed output before writing it and again before committing its receipt. Downloads require a committed receipt and verify the stored bytes before serving.
- Migration 026 enables the video workload and adds monotonic attempt progress. Percentages before completion are advisory and 100 is derived from a committed result. Recovering a job reruns the whole task, with progress scoped to each attempt. [Setup and fixture](VIDEO_WORKLOADS.md) · [ADR 0035](adr/0035-video-adapter.md)

### Video adapter verification

- Built `grid-video:dev` with `docker build -t grid-video:dev workloads/video`. Tested FFmpeg `5.1.9-0+deb12u1` in Linux containers on Windows with the image ID `sha256:b9f25ccce69bd0b70a97efd7ab37bcd8fafe2005f48b6e37a04933e4838386ee`.
- Generated a 127,077-byte synthetic sample with `./examples/video/generate.ps1 -ImageID $videoImage`. The Docker test passed both format conversions and the other five operations, checked 36-frame video outputs, AAC extraction, dimensions, compressed size and deterministic PNG ordering. The 1-second thumbnail and the second frame in the stride-12 archive were identical. It also passed version mismatch, input digest mismatch, truncated MP4, timeout and cancellation checks.
- The real local controller and authenticated worker uploaded the sample, ran a single task and committed a 12-frame ZIP spanning multiple result chunks. The test checked operator and worker authorization, committed progress, the downloadable checksum and rejection of an object corrupted before download. The PostgreSQL upgrade test preserved a preexisting build job, rejected progress before start and after completion, and checked monotonic progress, conflicting receipts, checkpoint rejection, idempotent receipts and progress after connection reset.
- `go test -p 2 -count=1 -timeout 510s -v ./...` passed 217 top-level tests without failures using disposable PostgreSQL, Redis and object storage, the reviewed local adapter images, browser integration and archived benchmark verification. Four optional performance tests skipped (`TestPerformancePartitionSizing`, `TestPerformanceSortScaling`, `TestPerformanceStages` and `TestPerformanceQueue`). The focused controller run used `go test -p 1 -count=1 -timeout 180s -v ./cmd/controller ./internal/postgres ./internal/workload/videojob -run '^TestVideo'`.
- `go test -race -p 1 -count=1 -timeout 260s -v ./internal/workload/videojob ./internal/postgres ./internal/sandbox ./cmd/controller -run '^TestVideo'` passed all four video tests under the race detector.
- `go vet ./...`, `go build ./...`, `gofmt -l cmd internal` and `git diff --check` passed. `go build ./cmd/controller ./cmd/worker` passed with `GOOS=linux GOARCH=amd64 CGO_ENABLED=0`.
- `npm.cmd run generate` regenerated the additive protobuf changes and `node_modules/.bin/buf.cmd lint` passed. The three setup snippets passed PowerShell parsing. The disposable stack started with `docker compose --env-file .tools/perf28/stack.env -p grid-p2-regression up -d --wait --wait-timeout 180`. Verified that no video containers remained, then ran `docker compose --env-file .tools/perf28/stack.env -p grid-p2-regression down --timeout 60` with volumes retained and stopped Docker Desktop.

**Scope and prerequisites.** Actual execution was on one Windows Docker host. Native Linux and physical multi-worker verification remain pending. This version accepts the limited MP4 profile in the guide and reports task-level progress through the API. Video storage uses administrator-managed retention. A controller failure between the object write and fenced commit can leave a blob without a receipt. The storage verifier stages complete objects on local disk before exposing bytes. Review disk capacity and exercise longer workloads before increasing the current limits.

## Approved software builds

- Added `grid.build.v1` and migration 025. The controller and worker approve one worker ID, ZIP digest, build profile, image ID, tool version and resource policy. No profile is enabled by default. See [setup and examples](BUILD_WORKLOADS.md) and [ADR 0034](adr/0034-offline-builds.md).
- CMake, Maven, Gradle, Go and Node.js use closed, dependency-free project templates. All build stages run in private, non-root, network-isolated Linux containers. The worker loads its own approved ZIP. No build tool, dependency installer or project script runs on the worker host.
- A content key covers the whole approval and embedded runner. Each prepared profile retains one successful result in the worker cache under the existing storage budget and lock. The worker verifies the ZIP, live image, approval, receipt digest and artifact SHA-256 on reuse. Changed approvals or damaged bytes force a miss. The controller accepts only fenced, matching receipts. Tool failures return bounded logs and exit status without caching an artifact.
- Local tests used Windows, Go 1.27.5, Docker Desktop with Linux containers and disposable PostgreSQL schemas. A real loopback controller and in-process worker ran the Node sample twice with separate jobs, downloaded both artifacts and verified the expected bytes and checksums. The upgrade test retained a Java job through migrations 001–025, reapplied migrations, checked idempotency, and rejected unapproved claims, unrelated receipts, checkpoints and incorrect fences.

### Build verification

- Ran `docker compose --env-file .tools/perf28/stack.env -p grid-p2-regression up -d --wait --wait-timeout 180`. PostgreSQL, Redis and object storage were healthy. The test environment used the loopback test database, cluster integration, local image IDs for build, Python, native, Java and dataset execution, Chromium and archived benchmark verification.
- `go test -p 2 -count=1 -timeout 480s -v ./...` passed 213 top-level tests with zero failures. The four opt-in performance tests skipped were `TestPerformancePartitionSizing`, `TestPerformanceSortScaling`, `TestPerformanceStages` and `TestPerformanceQueue`. The new build tests ran. The full run also passed browser integration, prior adapters, migration and task consistency tests.
- `TestBuildDocker` verified the five samples, expected archive symbols or class entries and exact Node output. Its Node cases exercised cache corruption, policy changes, version mismatch, actual CPU, memory and PID constraints, absence of the Docker socket and external network interface, nonzero exit with stderr, deadline, cancellation of a running container and cleanup. `TestBuildCachePolicy` checked quota reservation, cancelled publication, approval changes and independent corruption of receipt and artifact digests.
- `go test -race -p 1 -count=1 -timeout 300s -v ./internal/projectbundle ./internal/config ./internal/workload/buildjob ./internal/postgres ./internal/sandbox ./cmd/controller -run '^TestBuild'` passed all eight matching top-level tests. This was a focused race run. Five PowerShell blocks from the setup guide passed syntax parsing. The tests ran on one host.
- `gofmt -w cmd internal`, `gofmt -l cmd internal`, `go vet ./...`, `go build ./...` and `git diff --check` passed. Cross-built `go build ./cmd/controller ./cmd/worker ./cmd/grid-project` with `GOOS=linux GOARCH=amd64 CGO_ENABLED=0`. Ran `docker compose --env-file .tools/perf28/stack.env -p grid-p2-regression down --timeout 60`, retained volumes, checked for remaining GRID containers and stopped Docker Desktop. The local development image remains available.

The image was built with `docker build -t grid-build:dev workloads/build`. The initial Maven probe rejected a Jansi reset sequence and the compiler plugin required the Debian JUnit BOM even without project tests. The probe now handles that exact reset and the image includes the offline metadata. A controller test pinned to the previous image failed during replacement. Re-running against the new immutable ID passed.

Two earlier test runs encountered eight-second Docker create deadlines while the host was flushing image writes. The daemon later created eleven stopped probe containers across the two runs. Removed those exact test containers and rechecked after disk activity settled. A create timeout now reports unconfirmed cleanup and retains failed preparation state. A delayed daemon response can still require operator cleanup. No limits were relaxed.

General project dependency resolution, shared cache distribution, independent Linux hosts, physical multi-computer verification and long-running workload qualification remain pending. The development image uses distro tool versions. Review and patch the toolchain before broader use. The trust model assumes the worker owner controls the local state directory, image and Docker daemon.

### Measured worker build cache performance

Three paired runs per sample passed using `go test -p 1 -count=3 -timeout 360s -v ./internal/sandbox -run '^TestBuildDocker$'` with `GRID_TEST_BUILD_IMAGE` set to the reviewed local `grid-build:dev` ID `sha256:ecc9dd3e39c9bfcdf0b67186b802b40343393da87abd1ab304b0159bf08b308d`. The runner used one CPU core and 512 MiB. Times are medians in milliseconds with min–max in parentheses. Each row had one SHA-256 across three fresh builds and three hits.

| Tool | Cold ms | Warm ms | Cold / warm | Bytes | SHA-256 prefix |
| --- | ---: | ---: | ---: | ---: | --- |
| CMake 3.25.1 | 1466 (1406–1510) | 193 (186–213) | 7.6× | 1236 | `b9941240e218` |
| Maven 3.8.7 | 6648 (6612–7516) | 215 (203–218) | 30.9× | 1531 | `30034f00c41a` |
| Gradle 4.4.1 | 10403 (10380–10468) | 206 (193–267) | 50.5× | 592 | `bc3b62dda53c` |
| Go 1.19.8 | 1004 (973–1027) | 208 (199–214) | 4.8× | 2372 | `090c6ad03f82` |
| Node.js 18.20.4 | 1079 (1063–1136) | 196 (185–202) | 5.5× | 27 | `85716d6d6158` |

Each pair timed the first and second `Build.Execute` calls against a new worker cache with an already prepared toolchain. Timing includes ZIP staging, validation, image checks, Docker operations, local cache I/O and cleanup. The warm call reuses the complete result. It does not invoke the compiler. Excludes image preparation, initial packing, controller scheduling, network transfer and additional negative or invalidation tests. OS and Docker layer caches were left in place. These small local fixtures measure exact-repeat reuse only. They cannot predict incremental compilation, changed projects or LAN performance.

## Approved Java workloads

- Added `grid.java.v1` using the existing task lease, fencing and receipt handling. The controller and worker owner independently approve the named worker, project ZIP, immutable JDK image and version, main class, heap, resource limits and deadlines.
- Separate containers compile and validate the main method, generate the JAR, then verify its digest before running it. The worker checks declared JAR digests and the compiler disables annotation processing. GRID reports bounded stdout, stderr, stage exit status and downloadable artifacts.
- Added prime counting and a multi-file vector computation with reference outputs. Maven and Gradle dependency resolution, native Linux execution and physical cluster qualification remain pending. [Setup and limits](JAVA_WORKLOADS.md) · [ADR 0033](adr/0033-java-adapter.md)

### Java adapter verification

- Ran `go test -p 4 -count=1 -timeout 420s -v ./...` with disposable PostgreSQL, Redis and object storage and the reviewed image IDs, including `GRID_TEST_JAVA_IMAGE`. All 205 top-level tests passed. Four optional performance tests skipped (`TestPerformancePartitionSizing`, `TestPerformanceSortScaling`, `TestPerformanceStages`, `TestPerformanceQueue`).
- After the full suite exited, ran `go test -race -p 1 -count=1 -timeout 240s -v ./internal/projectbundle ./internal/workload/javajob ./internal/sandbox ./cmd/controller -run '^TestJava'`. All four focused tests passed, including container cancellation cleanup and the live worker run.
- The real controller and worker ran the checked-in multi-file example in Linux containers on Windows. It returned the reference value 32 in stdout and its artifact. Docker tests on OpenJDK 17.0.21.1 verified the approved dependency JAR, actual JVM and container RAM limits, compilation and entry point errors, exceptions, timeout and live cancellation.
- `gofmt -w cmd internal`, `gofmt -l cmd internal`, `go vet ./...`, `go build ./...` and `git diff --check` passed. Both examples packed with `go run ./cmd/grid-project pack`. Cross-built `go build ./cmd/controller ./cmd/worker ./cmd/grid-project` with `GOOS=linux GOARCH=amd64 CGO_ENABLED=0`.
- Tested a fresh schema through the integration suite. In a rolled-back PostgreSQL transaction, applied migrations 001–023, inserted legacy line-count, Python and C jobs, and applied migration 024 through `psql -X -q -U grid -d grid -v ON_ERROR_STOP=1`. The legacy jobs remained valid and a new Java job could be inserted.
- The first Java Docker test exposed an entry-point validation error for methods declaring checked exceptions. The validator now accepts that signature. A subsequent race run overlapping the full suite hit a Docker deadline and could not confirm cleanup. The full regression then passed with the same workload limits.

## Approved C and C++ workloads

- Added `grid.c.v1` and `grid.cpp.v1` with prepared GCC or Clang profiles, single-file and multi-file ZIPs, fixed compiler standards and flags, and optional execution. The named worker and controller bind local approval to the same exact ZIP, immutable image, compiler version and stage settings.
- Compilation and execution use separate restricted containers with independent deadlines and resource limits. The run container checks the executable digest before launch. Diagnostics, exit statuses, the ELF and run artifacts use the existing fenced result path. The compiler's failure status is retained and prevents execution. A task is complete once it has a durable report.
- Added C sum and C++ dot product examples with reference outputs. Native workloads are disabled by default, require a prepared private worker, and restart from compilation on retry. They do not implement general build systems or native Linux and physical-device qualification.
- [Setup, examples and limits](NATIVE_WORKLOADS.md) · [ADR 0032](adr/0032-native-adapters.md)

### Native adapter verification

- `go test -p 4 -count=1 -timeout 420s -v ./...` passed 201 top-level tests using the disposable services and approved local image ID in `GRID_TEST_NATIVE_IMAGE`. Four optional performance tests skipped (`TestPerformancePartitionSizing`, `TestPerformanceSortScaling`, `TestPerformanceStages`, `TestPerformanceQueue`). The regression suite included the native worker and Docker tests.
- `gofmt -w cmd internal`, `gofmt -l cmd internal`, `go vet ./...`, `go build ./...` and `git diff --check` passed. Cross-built `go build ./cmd/controller ./cmd/worker ./cmd/grid-project` with `GOOS=linux GOARCH=amd64 CGO_ENABLED=0`. Both examples packed with `go run ./cmd/grid-project pack`. Native Linux and physical multi-computer runs remain pending.
- `go test -race -p 3 -count=1 -timeout 180s -v ./internal/workload/nativejob ./internal/projectbundle ./internal/sandbox ./cmd/controller -run '^TestNative'` passed six top-level tests. The real Docker tests exercised GCC C compile-only mode, GCC C execution, Clang multi-file C++ execution, compiler and program failures, deadlines and live cancellation. The real controller and worker ran the checked-in dot product project and returned the reference value 32 in both stdout and its artifact. The lifecycle test used a simulated receipt to verify denial of an unapproved worker and rejection of corrupt artifact data.
- Applied migrations 001–022 in a disposable PostgreSQL transaction, inserted legacy line-count and Python jobs, and applied migration 023 with `psql -X -q -U grid -d grid -v ON_ERROR_STOP=1`. Legacy jobs survived and a native compile job could be inserted without a dataset. Rolled back the transaction.
- Built the test image with `docker build -t grid-native:dev workloads/native`. The first build hit a Debian mirror DNS failure. With download retries the image built, and tests ran against its immutable local ID. The first isolated GCC preparation returned a launch error. The standalone Docker probe and subsequent full focused race run passed.

## Approved Python workloads

- Added the `grid.python.v1` adapter for one nonempty managed dataset file, a ZIP installed by the worker owner, and an exact approved Python image and version. The controller and named private worker must configure the same invocation digest. Arguments, input hash, CPU, RAM and timeout are bound to the approval and cannot be overridden by a request.
- The worker verifies the package, prepared dependency receipt and dataset hash before launching an isolated container. Python runs non-root with no network, dropped capabilities, a read-only root, capped temporary storage and individual read-only file mounts. The worker reports bounded stdout, stderr, exit status and artifacts through the existing fenced task lifecycle. A nonzero exit status is retained in a completed invocation report. Cancellation and timeout use the existing worker deadline and container cleanup.
- Added numerical, CSV, matrix and text example projects. The adapter is disabled until explicitly configured. It accepts one approved invocation per worker profile and uses whole-invocation retries. Native Linux, physical testing and independent isolation review remain pending.
- [Setup and limits](PYTHON_WORKLOADS.md) · [ADR 0031](adr/0031-python-adapter.md)

### Python adapter verification

- `go test -p 4 -count=1 -timeout 420s -v ./...` passed 195 top-level tests. Four optional performance tests skipped (`TestPerformancePartitionSizing`, `TestPerformanceSortScaling`, `TestPerformanceStages`, `TestPerformanceQueue`). The run used the disposable services and test environment described below.
- `go test -race -p 2 -count=1 -timeout 180s -v ./internal/workload/pythonjob ./internal/sandbox ./cmd/controller -run '^TestPython'` passed four focused tests. The real controller and independent worker agent produced the correct CSV sum, stdout, stderr, nonzero exit status and artifact in Linux Docker on Windows. Live cgroups matched the configured CPU, RAM and PID limits. An unapproved worker could not claim the job. A separate Docker test cancelled a running container, verified removal, and exercised a deadline.
- Ran `gofmt -w cmd internal`, `gofmt -l cmd internal`, `go vet ./...`, `go build ./...` and `git diff --check`. Cross-built the controller and worker for Linux amd64 with CGO disabled. Packed all four checked-in examples with `go run ./cmd/grid-project pack`. The examples were verified for packaging. The live execution test used its own CSV fixture.
- Exercised migration 022 in the test suite on fresh schemas. Applied migration files 001–021 in a disposable PostgreSQL transaction, inserted a legacy job, then applied 022 using `psql -X -q -U grid -d grid -v ON_ERROR_STOP=1`. The legacy row remained valid and the transaction rolled back.
- An initial compile check found a protobuf field spelling error. The first live run also exposed that the scheduler only accepts CPU percentages of 10, 50 or 100. Both issues were corrected and the final checks passed.

## Project packaging and dependency preparation

- `grid-project pack` builds ZIPs from local directories. The authenticated operator API stores valid ZIPs by SHA-256 and verifies content and archive structure before download. The same bounded validator checks package contents on the worker. No archive is extracted.
- The worker owner explicitly approves a package digest and a prepared Python image ID. A fixed, isolated probe checks the manifest's exact dependency versions against the offline image. The image is reused with a local receipt for the most recent verified lock. The CLI reports status and bounded logs. Dependency resolution, installer execution and workload execution are outside this path.
- [Packaging and preparation commands](PROJECT_PACKAGING.md) · [ADR 0030](adr/0030-project-packaging.md)

### Package verification

- The final run of `go test -p 4 -count=1 -timeout 420s -v ./...` passed 191 top-level tests with zero failures using the disposable services and integration settings below. Four optional performance tests skipped (`TestPerformancePartitionSizing`, `TestPerformanceSortScaling`, `TestPerformanceStages`, `TestPerformanceQueue`).
- Formatting, `go vet ./...`, `go build ./...` and `git diff --check` passed. `go build ./cmd/controller ./cmd/worker ./cmd/grid-project` passed with `GOOS=linux GOARCH=amd64 CGO_ENABLED=0`. An initial serial suite run started before the ZIP extra-field changes were saved and failed compiling the changed package. The focused run below compiled and exercised the final code.
- Ran `go test -race -count=1 -v ./internal/projectbundle ./internal/sandbox ./cmd/controller -run 'Test(Archive.*|DirectoryPackaging|ZIPMetadata|DependencyPreparation.*|ProjectPackageStorage)$'` against the disposable local services. Seven focused tests passed, including the real object storage round trip, duplicate uploads, rejection of unauthorized access and corrupted data, and Docker rejection of a missing dependency. The archive tests cover path and type violations, invalid metadata, CRC failure, oversized files and reproducible directory packaging.
- The local CLI smoke test packed a directory, checked the printed digest against `Get-FileHash`, prepared Python 3.13.18, ran `runtime dependencies` twice and observed a cache miss followed by a cache hit. The source fixture would fail if evaluated. Runtime cleanup released the cached image tag. The worker had participation disabled.
- Dependency preparation currently checks preinstalled packages in the approved image. It supports Python only and retains one lock receipt per local cache. Native Linux and physical multi-computer runs are pending. Packaged execution requires independent isolation review and owner grants. Production intake also needs a package storage quota and retention policy.

## Workload security foundation

See [ADR 0029](adr/0029-workload-isolation.md) and the [threat model, owner commands and release gate](PROTOTYPE_2_SECURITY.md).

- The controller registry remains dataset-only. The worker rejects unknown assignment fields and adapter identifiers before reporting or staging. Signed CSV calculations retain their own owner, image and operation checks.
- Dataset containers and local diagnostics share isolation flags and require cgroup v2 and Docker's built-in seccomp profile. Runtime probes use bounded tmpfs, a cleared environment and fixed commands. See the threat model for the host and image trust assumptions.
- The local Python verification command requires a prepared image, identical live tag and image ID, owner cache capacity and a separate exact digest of the embedded program. Nothing in the controller, registration or desktop workflow can invoke the check. It produces no durable program grant.
- General-purpose remote execution remains disabled. User programs and archives are rejected. Before changing that boundary, independently review package handling, identity-bound and revocable grants, host isolation, bounded output collection and recovery. Verify across physical Windows and Linux machines.

### Security verification

- Ran `go test -p 1 -count=1 -timeout 420s -v ./...` against the disposable `grid-p2-regression` services using the test settings below, including both local image IDs. 184 top-level tests passed, zero failed. Four optional performance tests skipped (`TestPerformancePartitionSizing`, `TestPerformanceSortScaling`, `TestPerformanceStages`, `TestPerformanceQueue`). The console browser, storage, database, cluster and Docker integrations ran. No GRID probe or task containers remained in `docker ps -a`.
- Ran `go test -race -p 1 -count=1 -timeout 240s -v ./internal/sandbox ./internal/worker ./internal/project ./internal/config ./cmd/controller -run 'Test(Runtime.*|Approval|WorkerProjectOptIn|SignedProject|DockerIsolation|IsolationPolicy|WorkerRejectsUnauthorizedAssignment|WorkerCancellationAndTimeout)$'`. All 15 selected top-level tests passed with no race report or skips.
- Ran `gofmt -w cmd internal`, `gofmt -l cmd internal`, `go vet ./...`, `go build ./...` and `git diff --check` successfully. Cross-built `go build ./cmd/controller ./cmd/worker` with `GOOS=linux GOARCH=amd64 CGO_ENABLED=0`.
- On Windows with Linux Docker containers, built the CLI using `go build -o $bin ./cmd/worker` and isolated local settings with participation false. Ran `runtime prepare python --approve $image`, then `runtime verify python --approve $image --approve-code $code`. Substituting the image digest for the program failed as required. The reviewed fixture passed on Python 3.13.18. After `runtime clean python`, `runtime status` reported zero accounted bytes and an unprepared profile.
- The Docker tests check real cgroup limits, UID/GID, capabilities, seccomp mode, mount protections, environment, network interfaces and removal after normal exit, deadline and live cancellation. Unit tests cover stale or substituted approvals, quota and cleanup failures, unknown extensions and unauthorized assignments. Only the embedded benign program and test fixtures ran on Python. No hostile code, physical multi-host run or native Linux worker was tested.

## Worker runtime capability management

- Added independent controller and worker image allowlists for Python, GCC, Clang, Java, FFmpeg and NumPy. The worker's local CLI requires approval of the exact image ID and checks the owner's byte budget before running a fixed isolated version probe. GRID tracks the preparation result and retains the verified image under a private Docker tag.
- Added read-only worker discovery and diagnostics, scoped cleanup and bounded mTLS inventory reporting. Migration 021 stores reports with their database observation times and clears them on worker re-registration. Operator APIs list approved profiles and current per-worker capabilities. Stale, revoked and incompatible reports cannot advertise readiness.
- The cache tracks logical retained image bytes for GRID profiles. Images are loaded by the owner. Runtime profiles describe capability only. Existing adapters remain responsible for job admission. See [setup and diagnostics](RUNTIME_PROFILES.md) and [ADR 0028](adr/0028-worker-runtime-profiles.md).

### Runtime capability verification

- Ran `npm.cmd run generate`, `go vet ./...`, `go build ./...`, `gofmt -l cmd internal` and `git diff --check`. All passed. The new CLI also passed a separate process smoke check for `runtime status`, `runtime prepare python --approve IMAGE_ID` and `runtime clean python` with participation disabled. Its usage returned to zero and the original image remained available.
- Cross-built `go build ./cmd/controller ./cmd/worker` with `GOOS=linux`, `GOARCH=amd64` and `CGO_ENABLED=0`. Native Linux worker execution remains unverified.
- Ran `go test -race -p 1 -count=1 -timeout 180s -v ./internal/runtimeprofile ./internal/config ./internal/sandbox ./cmd/controller -run 'TestRuntime'`. Six top-level tests passed. Coverage includes registry validation, owner consent, budget enforcement, substituted tags, scoped cleanup, six version parsers, TLS and session authorization, revocation, expiration and real worker reporting. The real Python image reported version 3.13.18 on the local Windows host using Linux Docker containers.
- Ran `go test -p 1 -count=1 -timeout 420s -v ./...`. 180 top-level tests passed, including all four browser cases within the console test. No test failed. The opt-in performance cases `TestPerformancePartitionSizing`, `TestPerformanceSortScaling`, `TestPerformanceStages` and `TestPerformanceQueue` skipped.
- The initial Docker integration failed because the inspect template assumed an optional `Volumes` key was present. The corrected template treats an absent key as an empty declaration and still rejects images with volumes. The real integration passed after the correction.

The real integration uses the disposable settings described below and `GRID_TEST_RUNTIME_PYTHON_IMAGE` set to the full ID of a preloaded reviewed Python image. The GCC, Clang, Java, FFmpeg and NumPy probes were checked with version-output fixtures. Physical cluster verification and real-container qualification of those five profiles remain pending.

## Versioned workload specifications

- The specification describes the adapter version, runtime environment, resources, logical input and output artifacts, execution settings, timeout, retry, permissions and recovery. The registry lists seven categories. Dataset line counting, predefined dataset operations and the signed CPU pilot are the existing executable entries. The six expansion categories reject submissions until reviewed implementations exist.
- Operator REST now supports submission, adapter discovery and an effective job specification. Migration 020 stores immutable specifications with new jobs and projects known metadata for older ones. Idempotency digests, task manifests, and the ownership and worker protocols retain their existing contracts. See the [workload API](PROTOTYPE_2_ARCHITECTURE.md#versioned-workload-contract) and [ADR 0027](adr/0027-workload-specifications.md).
- Migration coverage starts with schema 019 and an old idempotency receipt, applies 020 twice, then verifies replay, readback and eligibility. API coverage checks strict decoding, permissions and policy validation, old submission compatibility, and real signed execution through the versioned route.

### Workload contract verification

- Ran `go test -p 1 -count=1 -timeout 120s -v ./internal/workload ./internal/postgres ./cmd/controller -run 'Test(VersionedRegistry|WorkloadSpecification.*)$'`. Registry, migration and REST checks passed.
- Ran `go test -race -p 1 -count=1 -timeout 180s -v ./internal/workload ./internal/postgres ./cmd/controller -run 'Test(VersionedRegistry|WorkloadSpecification.*|SignedProject|ManagedIdempotency)$'` against the final schema. Five top-level tests passed, including the legacy escaped NUL round trip, with no race reports.
- Ran `go test -p 1 -count=1 -timeout 420s -v ./...` on the final code. 174 top-level tests passed, including the PostgreSQL upgrade, signed Docker workload, desktop agent and console integration. The console test passed four browser cases. Four opt-in performance tests skipped, namely `TestPerformancePartitionSizing`, `TestPerformanceSortScaling`, `TestPerformanceStages` and `TestPerformanceQueue`. No test failed.
- Ran `go vet ./...`, `go build ./...`, `gofmt -l cmd internal` and `git diff --check`. All passed. Checked local documentation links.

Testing used the same disposable Windows-hosted PostgreSQL, SeaweedFS and Redis stack, local Linux container image and Chromium configuration described below. Runtime-specific adapters, per-job deadline overrides and physical multi-host verification remain outside this milestone.

## Delivered

- An offline Go tool generates a signing seed, signs a closed manifest and verifies a package. The controller and participating worker verify independent local copies and require an approved worker identity. Only direct private IPv4 or loopback worker connections qualify.
- Authenticated workload submission and runtime counts reuse managed dataset intake. The pilot `grid.cpu.v1` adapter compiles a signed numeric-column summary to the existing predefined Docker operation. One package and image pin are supported per process. Project participation requires additional opt-in. Ordinary dataset handling remains available.
- Additive claim and assignment fields, PostgreSQL migration 019, job identity protection, retry deduplication, capability-aware claim and candidate selection and ETA. Existing lease fencing, checkpoints, bounded activity logs, cancellation and artifact endpoints remain in use.
- Compose now allows eight SeaweedFS volumes so a fresh installation can allocate both the default and GRID collections. The database schema upgrades automatically on controller startup.

## Local evidence

One Windows host, Linux Docker containers, loopback PostgreSQL 17, SeaweedFS 3.97 and Redis. The project test used an authenticated in-process Go agent with a real Docker executor and a second authenticated gRPC test client. Prototype 1 tests also exercised a separate worker executable, desktop agent protocol, controller restart, migrations from earlier schemas, object storage, checkpoint recovery, browser console and cancellation.

`TestSignedProject` uploaded a real CSV, rejected unauthenticated submission, an unapproved digest and an operation override, and confirmed the job binding resisted mutation. An unlisted enrolled worker presenting the right digest could only claim the ordinary managed job. The approved worker returned count 2 and sum 6 for values 2 and 4. The test checked activity and advertised capacity. `TestProjectRetryAndSubmissionIdentity` expired a lease in a disposable database, reset pooled connections, rejected a changed image and a missing digest, reclaimed with a higher fence and rejected the late report.

### Commands and outcomes

Run from the repository root with the [test environment](../README.md), a disposable database, matching `GRID_OBJECT_*` settings, `GRID_TEST_CLUSTER=true`, `GRID_TEST_IMAGE_ID` set to the reviewed local image, `GRID_TEST_WEB=true` and `GRID_TEST_CHROMIUM` pointing at local Chromium. `GRID_BENCH=verify` and `GRID_BENCH_RUN=all-18432111` checked 29 archived runs and seven fixture sets locally. Verification requires the corresponding archive. No new performance measurements were made. The local env file and logs under `.tools` are excluded from Git.

| Check | Result |
| --- | --- |
| `npm.cmd run generate` | Regenerated Go bindings from the additive protocol changes |
| `docker compose --env-file .tools/perf28/stack.env -p grid-p2-regression config -q` and `up -d --wait --wait-timeout 310` | Local services healthy. Recreated only the object service after the capacity fix and exercised uploads and downloads |
| `go test -p 1 -count=1 -timeout 420s -v ./...` | 169 top-level passes, zero failures, four skips. Four browser cases passed within the console test. This run began before the final private-peer guard and the separate PostgreSQL retry test |
| `go test -race -p 2 -count=1 -timeout 240s -v ./internal/project ./internal/config ./internal/eta ./internal/scheduler ./internal/worker ./cmd/grid-project ./cmd/controller -run 'Test(Approval\|OfflineTool\|WorkerProjectOptIn\|SignedProject\|ProjectCapacity\|Concurrent.*\|.*Reconnection.*\|.*Shutdown.*)$'` | Eight matches passed. The scheduler package had no matching race cases |
| `go test -race -count=1 -timeout 180s -v ./internal/postgres -run '^TestProjectRetryAndSubmissionIdentity$'` | Passed |
| `go test -race -p 1 -count=1 -timeout 240s -v ./internal/config ./internal/transport ./internal/controller ./cmd/controller -run 'Test(.*Worker.*\|.*Project.*\|.*Auth.*\|.*Registration.*\|.*Claim.*)$'` | 13 matches passed after the private-peer guard, including signed Docker execution. Race selections overlap |
| `go vet ./...`, `go build ./...`, `gofmt -l cmd internal`, `git diff --check` | Passed. Five setup snippets parsed with the PowerShell parser |

**Failures encountered.** The first parallel suite had seven failures, including storage errors and a browser timeout. The object service reported no writable volumes for the GRID bucket with the original limit of four. The project fixture also initially failed upload and then tried the placeholder port zero. It now uses the allocated controller address. After the storage fix the parallel suite had 168 passes, four skips and one desktop test failure at PostgreSQL startup. The serial run passed that case without relaxing its timeout. The precise cause of the parallel startup failure remains unconfirmed.

**Skipped.** `TestPerformancePartitionSizing`, `TestPerformanceSortScaling`, `TestPerformanceStages` and `TestPerformanceQueue` are opt-in measurements. No complete race suite, Linux worker runtime, physical network test, full native installer test or hardware quota audit was performed here.

## Next prerequisites

All [physical scenarios](MULTI_DEVICE_TEST_PLAN.md) remain **PENDING PHYSICAL VERIFICATION**. Test signer rotation and approval withdrawal during active jobs, clean upgrade and restore, multi-host checkpoint handoff with changed packages, resource enforcement and failure behavior on each target OS. Recheck concurrent database startup under contention. General executable submission remains disabled. No production readiness or exactly-once execution claim.
