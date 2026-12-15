# GRID Prototype 1 fix report

15 December 2026 · Windows amd64 · Go 1.27.5 · local Docker Linux containers

**Decision.** All nine confirmed findings from the [independent audit](PROTOTYPE_1_AUDIT.md) have implementation changes and regression evidence. The audit recorded no P0 findings. Both P1 reproductions now fail closed. This is a local Prototype 1 verification. Multi-host deployment, clean Windows installation and production security remain unverified. Keep Prototype 2 disabled.

## Phase 26 resumption · 15 December 2026

The checkout had no Git commit to diff against. The source files were untracked. The earlier local hash inventory, report and saved test logs supplied the baseline. The README and controller entry point had changes since that inventory, along with the offline verifier and its test. These were retained. The earlier standard run contained 155 passes. Its race run covered 154, with the verifier passing separately. The [original evidence](#test-and-build-evidence) and [original process run](#independent-process-run) below describe that snapshot.

R04, R06, R07, R08 and R09 already had fixes and regression evidence. R01, R03 and R05 passed their original cases but needed the additional fixes below. R02 had a working release gate that needed to run again after changes to the Go build. No P0 issue was reported or reproduced.

| Finding | Evidence before the follow-up | Change and regression |
|---|---|---|
| R01 · P1 | A reversed partition list, a corrupt digest on the CSV sibling used for header validation, and an output missing the configured transform column each passed receipt validation. Mismatched sibling headers were already rejected. | [Receipt validation](../internal/postgres/predefined.go) checks ordered task keys against the pinned manifest under the parent lock and verifies the CSV sibling before trusting its header. The [CSV reducer](../internal/workload/predefined/reduce.go) requires filter and transform columns. [TestReceiptManifestAndSiblingIntegrity](../internal/postgres/receipt_integrity_test.go) covers all five cases, including the analogous filter case, rollback and valid retries. |
| R02 · P1 | After the Go changes, `npm.cmd run verify:desktop` rejected the earlier Phase 26 package with a worker mismatch. | Preserved that build locally and rebuilt the package through the release gate. This mismatch was a source revision change. The seven advisory matches belonged to the older audit package. |
| R03 · P2 | A sweep claimed a stale reservation, then an operator retried deletion. Quota returned to zero while a real S3 multipart upload remained. The retry had skipped abort because it was not a sweep. | [Both paths](../internal/ingest/service.go) abort incomplete uploads before object deletion and quota release. [TestMultipartReconciliation](../cmd/controller/cleanup_integration_test.go) checks the multipart listing for both paths. [TestAbandonedReservationRecovery](../internal/postgres/cleanup_test.go) also injects an abort failure and checks that no deletion or quota release occurs. |
| R05 · P2 | With B overdue for the queue head, pollers A and C both returned empty despite having other preferred tasks. The early return blocked the whole window. | [Dispatch](../internal/scheduler/elastic.go) yields the head while allowing other callers to take their own later preferences. [TestFairHandoffLeavesOtherHintsAvailable](../internal/scheduler/fair_window_test.go) checks all three pollers against the same window. No hint grants a lease. |

The pre-fix commands were `go test -count=1 -v ./internal/postgres ./internal/scheduler -run 'TestReceiptManifestAndSiblingIntegrity|TestFairHandoffLeavesOtherHintsAvailable'` and `go test -v -count=1 ./cmd/controller -run TestMultipartReconciliation`. Three initial fixture attempts to mutate a leased task were rejected by the database transition guard. Those setup errors provided no evidence of a product defect. The final fixtures alter disposable manifest and digest rows without disabling any guard.

The ordered comparison reads up to 256 task keys per receipt. Payload validation still reads at most the current result and one sibling. It does not rehash every prior result on each commit. Download and the offline verifier check the entire stream. Object deletion now requires permission to list and abort incomplete uploads even on an operator retry. An unavailable storage service can delay quota release.

### Final checks after resumption

These checks used the same integration environment and pinned execution image listed in [test and build evidence](#test-and-build-evidence). Test counts refer to top-level Go cases. Browser scenarios and benchmark fixtures are nested evidence.

| Command | Result on the resumed checkout |
|---|---|
| `docker compose config -q`, `docker compose up -d --wait --wait-timeout 310` | Local PostgreSQL, Redis and SeaweedFS available. Database fixtures used disposable schemas. |
| `go test -count=1 -v ./cmd/controller ./internal/postgres ./internal/scheduler ./internal/workload/predefined -run 'TestMultipartReconciliation\|TestReceiptManifestAndSiblingIntegrity\|TestFair\|TestValidateBeforeReceipt\|TestAbandonedReservationRecovery'` | Eight matching tests passed. The filter matched no tests in the predefined package. The subsequent full suite exercised it and the additional abort failure check. |
| `go test -p 1 -count=1 -timeout 300s -v ./...` | **158 passed, zero failures or skips.** Includes database migrations, recovery and concurrency, real object storage, container isolation, Redis, authenticated RPC, the desktop-mode Go worker and three Playwright console cases. The benchmark verifier checked 45 saved runs and seven fixture sets. No fresh benchmark timings were collected. |
| `go test -race -p 1 -count=1 -timeout 300s -v ./...` | **158 passed, zero failures or skips.** The 158 distinct top-level names matched the standard suite. No race diagnostics under Windows CGO with UCRT64 GCC. This is evidence for the exercised interleavings only. |
| `gofmt -w cmd internal`, `gofmt -l cmd internal`, `go vet ./...`, `go mod verify`, `go build ./...` | Passed. The format check returned no paths. Linux amd64 worker cross-build passed with `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o .tools/resume26/worker-linux ./cmd/worker`. |
| `npm.cmd run release:desktop` and `powershell.exe -NoProfile -File apps/desktop/tests/windows-smoke.ps1 -Profile release` | Release built and verified the new NSIS payload. All four unpackaged views loaded with participation off and no automatic worker. Digests are under R02. |
| `.tools/audit/govulncheck.exe ./...`, packaged worker `govulncheck -mode binary`, `npm.cmd audit --json` | Exit zero and no reported vulnerabilities. This does not cover the operating system or container layers. The earlier Rust comparison remains cached evidence. |

`docker compose down --timeout 60` removed the test containers and network with volumes retained. The earlier static web build, Rust tests, simulated desktop bridge tests, slow-start drill and historical database copy exercise remain prior evidence. They were not rerun because their implementation and inputs were unchanged. Runtime integration and packaging were repeated for the new Go code.

### Resumed end-to-end verification

The checked paths include dispatch, result commitment and upload deletion. For this reason the independent process test ran again after the changes. Each binary was built with `go build -trimpath -o .tools/resume26/<name>.exe ./cmd/<name>` for `controller`, `grid-cert` and `worker`. The local harness was copied unchanged to a separate output directory and invoked as `python -u .tools/resume26/processes.py`. This ignored harness is local evidence. It is not part of a clean checkout. The experiment used two independent Windows worker processes on one host with one slot and 128 MiB per profile, isolated credentials and schema, loopback listeners and the same Docker image and input as the original run.

- Job `de7551da-2a4c-4ed3-a09d-75c9c1bd3ac8` completed 32 partitions split 26 and 6 across the two processes. Intervals overlapped. The benchmark projection showed two peak workers and no retries. Unauthenticated listing returned 401 and duplicate submissions returned their original job IDs.
- Job `4e2ca9a3-4aa7-4a36-abab-ddd0fbabc543` lost worker one after 512 committed records. Health progressed from busy through degraded and suspected to offline. ETA capacity fell from two slots to one. The estimate stayed low confidence with no numeric prediction. After a forced controller restart, the cluster ID and first artifact persisted. Attempt one expired. Attempt two restored one batch on worker two and completed about 29 seconds after the kill. The projection showed two participants, peak one and one retry.
- Both outputs matched the 26-byte reference on repeated downloads and had SHA-256 `89fce636b08ef61a7b55c870b0495795394bdeeaed44f25b64c5b99186a8cbec`. Worker one rejoined with clean staging. The harness deleted its dataset and removed its temporary schema. These timings include competing test activity and do not establish benchmark performance.

## Findings, changes and regression evidence

The original audit remains a historical baseline. This report supersedes its release artifact details. [ADR 0024](adr/0024-prototype-remediation.md) records the changed recovery and validation rules.

### R01 · P1 · Accepted result could prevent all downloads

- **Before.** Replayed the one-record PostgreSQL fixture. Replacing the reported line count with two passed envelope checks, set the job to succeeded and made artifact reduction fail. The correct retry was then stale. Format-specific validation occurred only after immutable commitment.
- **Change.** [Attempt resolution](../internal/postgres/attempts.go) calls [receipt validation](../internal/postgres/predefined.go) under the existing parent and attempt locks for whole reports and final cumulative batches. The actual [artifact writer](../internal/workload/predefined/reduce.go) checks the bounded envelope and, for tabular CSV, a committed sibling for header agreement. Numeric means must match the exact sum and count. Extracted JSON objects cannot include unrequested keys. The lease deadline is rechecked after reduction. No new ownership path was added.
- **After.** `TestValidateBeforeReceipt` covers a rejected count, zero committed receipts, still-running job, corrected submission under the same valid lease, exact replay and artifact generation for both whole and batched tasks. Existing split-brain, deadline, checkpoint fallback, stale cursor, recovery and reference-output tests passed. The process test returned the exact expected output twice per job.
- **Historical data.** [Controller verification](../cmd/controller/verify.go) provides `go run ./cmd/controller verify-results` for a migrated offline database. It uses read-only connections and logs failing job IDs without output contents. `TestOfflineArtifactVerification` passed a valid result and rejected a corrupted digest. A failed old artifact needs investigation and, if invalid, explicit resubmission from trusted input with a new key. Existing results are never silently rewritten. Enrolled workers can still provide plausible incorrect answers.

### R02 · P1 · Windows package contained a stale worker

- **Before.** The original extracted worker produced seven binary advisory matches in x/net v0.48.0 and gRPC v1.79.3. Updating Go dependencies had left the existing NSIS payload untouched. The new release check rejected the original package with a worker mismatch.
- **Change.** [Release scripts](../package.json) and [package verifier](../apps/desktop/verify-package.mjs) build the Tauri bundle, extract its worker using 7-Zip, compare SHA-256 against an independent trimpath build, print Go module versions and run binary govulncheck. A missing tool, mismatch or advisory failure makes the release command fail. Use `npm run release:desktop` and `npm run verify:desktop`. Raw Tauri packaging alone bypasses the final check.
- **After.** The rebuilt [Windows package](DESKTOP.md) contained x/net v0.64.0 and gRPC v1.83.2. The extracted worker matched the independent build and the release sibling. Binary and source scans returned no findings. Retire any copy of the former installer with digest starting `DF8AF0C6`. Local output is unsigned and ignored by Git.

The following digests replace the intermediate Phase 26 installer (`0a8d3e31…`) and worker (`31225776…`). The final payload matched both the independent Go build and the adjacent release worker.

| Verified output after resumption | SHA-256 |
|---|---|
| `apps/desktop/target/release/bundle/nsis/GRID Worker_0.1.0_x64-setup.exe` | `e5a1a9a33ce4314ed696b6ec5b064acbd387cc151a931be54ef04960a320ba3e` |
| Extracted `grid-worker.exe` | `0ff6137537c5cd8af043ead2ccf07107401b90474042434e296e239f1af58ea5` |

### R03 · P2 · Abandoned uploads kept invisible quota

Reopening the original two-byte reservation fixture returned zero visible datasets, missing on ordinary deletion and quota exceeded on another reservation. Deferred cleanup could not survive process loss. [Migration 018](../internal/postgres/migrations/018_dataset_cleanup.sql), [catalog](../internal/postgres/datasets.go), [ingestion](../internal/ingest/service.go), [object storage](../internal/storage/objects.go) and [controller startup](../cmd/controller/engine.go) now provide bounded reconciliation. Uploads have a 15-minute context. A database-clock claim hides non-ready records older than 30 minutes and prevents publication. Cleanup aborts multipart uploads and deletes exact managed keys before releasing quota. Interrupted cleanup is reclaimable after five minutes. Each pass has a 45-second deadline and selects up to eight datasets. The authenticated list reports unpublished `reserved_bytes`.

`TestAbandonedReservationRecovery` exercised an active writer, aged reservation, failed object deletion, backoff, publication rejection, successful retry, quota reuse and ready-dataset protection with real PostgreSQL and a fault-injection object implementation. `TestDatasetStorage` passed with SeaweedFS. An actual multipart server crash during upload was not forced.

### R04 · P2 · Worker death left a created Docker container

The audit observed a container left between create and start. The regression fixture creates this state directly. [Sandbox profile management](../internal/sandbox/profile.go), platform-specific file locks, [the worker entry point](../cmd/worker/main.go) and [batch staging](../internal/worker/batches.go) now use a locked private profile root. Before probing execution the worker reconciles containers with its own owner label and stale task and partition staging. Failed cleanup prevents execution.

`TestProfileRecovery` used real Docker, rejected a second live profile lock, removed the owned orphan and stale files and left the unrelated container alone. In the independent process run the killed worker restarted with clean staging. Automatic cleanup requires reopening the same profile and daemon. Older unlabelled resources require manual review. The worker never performs a global Docker prune.

### R05 · P2 · Routing preferences defeated fairness

Replayed the scheduler probe. All four strategies chose overdue B, but dispatch granted the hinted task to A. Under completion time, 0.1 and 1.0 available CPUs originally had identical service estimates. [Dispatch](../internal/scheduler/elastic.go) now consults fleet fairness before following the queue-head hint. [Policy scoring](../internal/scheduler/policy.go) uses the same CPU-adjusted model for tasks, siblings and routing. [Database placement](../internal/postgres/elastic.go) checks the candidate's cooldown and records fair handoffs. Decisions distinguish scored from eligible workers. Round robin has no numeric score in the console.

`TestFairDispatchAndHeadroom` passed all strategies and checked cooldown, slow transfer and CPU headroom. The first `TestFairDispatchPersists` run exposed different reliability priors after one success. The final rule allows forecast differences up to the smaller of 5% of donor service time and the minimum gain **only when transfer cost does not increase**. All ordinary steal thresholds remain in place. The persisted handoff, concurrent recovery and cooldown tests passed. See [scheduling policy](SCHEDULING.md) for the scope of the fairness rule.

### R06 · P2 · Serial retries appeared eligible for speedup

The original API counted distinct participants across retries, including a two-worker serial recovery. [Benchmark SQL](../internal/postgres/console.go) now computes peak overlap of successful execution intervals using simultaneous timestamp deltas. The single-live-task-per-worker invariant makes these distinct worker slots. Missing timing remains unknown. [Console comparisons](../apps/web/app/insights.tsx) require a matching signature, no retries and observed overlap for the parallel run. The table shows participants, peak parallelism, partition count and retries separately.

`TestBenchmarkHandoffIsSerial` reproduced a single-partition handoff with two workers, peak one and one retry. [Playwright](../apps/web/tests/console.spec.ts) excluded serial and retry runs from a fixture comparison and verified real history columns. The live process run confirmed 2/32/2/0 and 2/1/1/1 for participants, partitions, peak and retries. These are worker identities on one host.

### R07 · P3 · Redis readiness signals had no worker path

Source tracing confirmed only the publisher was wired into production. The [Redis listener](../internal/notify/redis.go) now coalesces hints through [the controller](../internal/controller/server.go). Empty authenticated claims can wait outside the transaction for up to 1.5 seconds, capped at 256 concurrent waits. A signal allows one new database claim. [Worker polling](../internal/worker/execution.go) accounts for the elapsed request time. No Redis credentials reach workers. The [architecture diagram](ARCHITECTURE.md) now separates desktop and Redis nodes.

`TestRedisListener` used Compose Redis. `TestClaimHintRechecksQueue` exercised duplicate hints, a wake without work and a missing hint followed by another poll. PostgreSQL still authorizes every assignment. The independent two-process rerun enabled Redis.

### R08 · P3 · Slow recovery exceeded the Compose readiness window

The original startup failed at the old health window while PostgreSQL was recovering. The ordinary startup on this pass was fast. [Compose](../compose.yaml) now has four minutes of PostgreSQL startup grace and probes TCP readiness. [The isolated test](../scripts/test-slow-start.ps1) used the Compose probe settings, a 70-second pre-start delay, private temporary storage and no published ports. It reached healthy at about 77.8 seconds without a premature failure. The real Compose stack also reached healthy after recreation. [Setup instructions](../README.md) include a bounded wait and non-destructive diagnosis. Real slow-disk crash recovery was not induced.

### R09 · P3 · Container logs reported the wrong operation

The original word-frequency run emitted the hardcoded line-counter label. [Sandbox execution](../internal/sandbox/docker.go) now derives the operation from the validated allowlist and correlates fixed diagnostic events with the generated container name. `TestOperationDiagnostics` checked two operations, owner labels and rejection of unrecognized log content. Live logs showed `text.words` and the matching local container name. No raw container output, lease or credential was added.

## Independent process run

The audit harness was repeated with newly compiled `controller`, `grid-cert` and `worker` binaries, a fresh temporary CA, separate worker bundles and profiles, an isolated PostgreSQL schema, SeaweedFS, Redis and the pinned Docker image. Two native Go processes ran on **one Windows computer**. The same 65,536-byte input and submission replay procedure from the [original process experiment](PROTOTYPE_1_AUDIT.md#independent-end-to-end-evidence) were used. The ignored local harness was run with `python -u .tools/fixes/processes.py`. It also checked the new benchmark columns and restarted the terminated profile.

- Job `0ce502bc-6547-4efa-883e-c4614d7503ad` completed 32 partitions, 28 on worker one and four on worker two. Their execution intervals overlapped. Anonymous listing returned 401. Idempotency replays preserved the IDs.
- Job `49022c99-70b6-44f4-b35e-92b694cd5c23` began with eight batches. Worker one was killed after 512 committed records. Health moved through degraded and suspected to offline. Eligible slots fell from two to one. The controller was killed and restarted. The cluster ID and first artifact survived. Attempt one expired and attempt two on worker two restored one batch and succeeded. Kill to completion took approximately 28 seconds, including lease expiry.
- Both downloads matched the 26-byte reference `{"blue":8192,"green":4096}` and SHA-256 `89fce636b08ef61a7b55c870b0495795394bdeeaed44f25b64c5b99186a8cbec`. The killed profile rejoined online and its staging was clean. The upload and disposable schema were removed.

## Test and build evidence

The audit baseline was 145 passing top-level Go tests and 44 selected race tests. Final commands ran at the repository root with installed dependencies and workspace-local toolchains. The configured runs used `GRID_TEST_DATABASE_URL`, `GRID_TEST_CLUSTER=true`, `GRID_TEST_WEB=true`, `GRID_TEST_CHROMIUM`, `GRID_BENCH=verify`, `GRID_BENCH_RUN=all-2961642095` and `GRID_TEST_IMAGE_ID=sha256:98cbb49997ad326e1b4c49666b93be77fc6dafd2d22cd0ea880ae118ce04ea94`. Database credentials and host-specific secrets are omitted.

| Command | Result |
|---|---|
| `go test -p 1 -count=1 -timeout 300s -v ./...` | **155 top-level passes, zero failures or skips**. Includes PostgreSQL, storage, real Docker, Redis, authenticated RPC, Playwright, lifecycle, lease, checkpoint, recovery, power, ETA and operation tests. |
| `go test -race -p 1 -count=1 -timeout 300s -v ./...` | **154 passed, no skips or race diagnostics** with Windows UCRT64 GCC and CGO. This run started before the offline verifier test was added. |
| `go test -race -count=1 -v ./cmd/controller -run TestOfflineArtifactVerification` | One additional pass. Comparing test names showed this was the only standard-suite case absent from the earlier race run. |
| `go vet ./...`, `go mod verify`, `gofmt -l cmd internal`, `go build ./...` | Passed, no formatting paths reported. `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o .tools/fixes/worker-linux ./cmd/worker` also compiled. |
| `npm.cmd run lint`, `npm.cmd run build`, `go test -count=1 -timeout 150s -v ./cmd/controller -run TestConsoleBrowser` | Lint and static export passed. Three Playwright cases passed, including the live controller, upload, processing, download, worker controls and benchmark table. |
| `npm.cmd run release:desktop`, `npm.cmd run test:desktop` | Built the worker, TypeScript/Vite UI, Tauri application and NSIS package using the [documented Windows GNU workaround](DESKTOP.md#verified-windows-build). Extracted binary verification passed. Three browser tests passed using a simulated native bridge. |
| `cargo test --release --locked --manifest-path apps/desktop/Cargo.toml` and `powershell.exe -NoProfile -File apps/desktop/tests/windows-smoke.ps1 -Profile release` | Two manager tests passed. All four unpackaged native views loaded with no automatic worker. The real Go desktop-mode integration test passed separately. |
| `govulncheck ./...`, packaged `govulncheck -mode binary`, `npm.cmd audit --json` | No findings on the corrected inputs. Supplemental cached RustSec range comparison over 390 locked packages found no affected versions among 69 advisory/version pairs. This is a cached comparison. No fresh cargo-audit or container layer scan. |
| `docker compose config -q`, `docker compose up -d --wait --wait-timeout 310`, `pwsh -NoProfile -File scripts/test-slow-start.ps1` | Passed. `docker compose down --timeout 60` stopped the stack and retained volumes. |
| Database upgrade and `go run ./cmd/controller verify-results` | A copied migration-002 public schema upgraded to 018 and retained two legacy jobs. It had zero managed successes. Original database remained at 002 with two jobs. The separate managed fixture checked a real success and a deliberately damaged receipt. |
| Benchmark verification | Rechecked 45 saved runs and seven fixture sets. No fresh multi-device benchmark or speedup claim. |

### Failed checks and subsequent actions

- The original count and quota probes reproduced R01 and R03. The old package scan returned exit 3 and the new verifier rejected it. The original dispatch probe reproduced R05 in all four strategies.
- The first sandbox test compile failed on an unused test import. It was removed and the real Docker tests were rerun. The first persisted fairness test failed and led to the bounded cost rule above. An early format command passed a literal wildcard on Windows. The full directory format and check were then run.
- The first full suite had 153 passes and one failure. The test selector for “Score” matched both “Score” and “Scored / eligible”. Exact assertions now check both columns. The browser suite, full standard suite and race run passed after correction.
- Running the read-only verifier against the old local schema failed because managed workload columns did not exist. The first isolated restore encountered an existing empty public schema in the new database. Renaming that empty template schema allowed the copy, upgrade and verification to proceed. Both disposable databases were removed. No migration was applied to the original database.

## Unresolved defects and remaining limits

No original reproduction remains open within the exercised environment. This does not establish production readiness. The supported controller remains loopback-only. No physical multi-host cluster, Linux agent runtime, deliberate battery discharge, full installer lifecycle, Windows MSVC build, long-duration stress test or real storage power-loss drill was verified. A clean install and upgrade on a separate Windows device remain release prerequisites. Re-check the installer on the target machine and protect private profiles with owner-only ACLs.

Resource admission is per profile, with one active task per worker. Different accounts or profiles can share the same host. PostgreSQL and S3 cannot commit atomically. The new sweep requires intact metadata and a trustworthy clock, and existing orphaned host upload files may still need manual cleanup. Very large historical tables, long-lived controller outages, stale backup restoration and hardware enforcement still need dedicated testing. Trusted worker computations can repeat. Fencing controls which attempt may commit. It cannot prove the mathematical truth of an answer.
