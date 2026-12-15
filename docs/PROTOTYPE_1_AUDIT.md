# GRID Prototype 1 independent audit

15 December 2026 · Windows amd64 · Go 1.27.5 · local Docker Linux containers

**Decision — hold Prototype 2 and the existing Windows installer.** The local execution path works across independent processes. A one-partition fault test recovered on a different worker after both a worker kill and a controller restart. Two high-severity issues change the release decision. The database can permanently accept a structurally inconsistent result, and the installer identified as verified in [DESKTOP.md](DESKTOP.md) contains an older worker with seven Go advisory matches. Multi-host deployment remains outside the current controller configuration.

## Scope and method

I used [AGENTS.md](../AGENTS.md), [project state](PROJECT_STATE.md), [roadmap](ROADMAP.md), [architecture](ARCHITECTURE.md), the ADR series through [0023](adr/0023-prototype-security.md), the API, TLS, dataset, workload, isolation, scheduling, benchmark and desktop guides and the earlier [security review](SECURITY_AUDIT.md) as requirements and leads. Evidence below comes from this review's source traces, commands and fixtures. The review covered the Go commands and internal packages, migrations, protobuf contract, image entry point, infrastructure, both application stacks and packaging. Generated bindings, dependencies, every OS path and container layers did not receive individual line-by-line review.

There was no Git HEAD. Before and after the review, the ordered SHA-256 manifest of 221 non-ignored project files outside `docs/` had digest `F64221AE935D44E8F8665F44D640ABBB35C5F2630D2F56A8EF9A655718EE2BF0`. No application source was changed. Local probes, logs and build products are outside the source inventory. No application fixes were applied.

## Feature verification matrix

**VERIFIED** means exercised successfully within the stated scope. **PARTIALLY WORKING** means a demonstrated subset with a material gap. **IMPLEMENTED BUT UNTESTED** means code exists without a relevant run. **BROKEN** means an observed failure defeats the stated path. **NOT IMPLEMENTED** means the required path is absent. Subfeatures have separate ratings below so local success cannot imply cross-device readiness.

| # | Feature | Status | Evidence and boundary |
|---|---|---|---|
| 1 | Controller startup and persistence | VERIFIED | Fresh and upgrade migrations, bind failure, shutdown and restart tests passed. The replacement process returned the original cluster ID and prior artifact. The Compose health window failed once, R08. |
| 2 | Worker registration and authentication | VERIFIED | Two separately issued identities registered via mTLS. Wrong CA, server name, registration replacement and revocation cases passed. Local CA provisioning only. |
| 3 | Hardware discovery and reporting | VERIFIED | Native Windows sample plus counter-delta, presence and telemetry session tests. Observed architecture, CPU model and cores, RAM, storage, GPU, battery, charging, benchmark and limit fields at the controller. Field presence alone does not validate sensor precision. First CPU utilization needs a second sample. |
| 4 | Dataset ingestion and storage | PARTIALLY WORKING | Real S3-compatible upload, SHA-256, unauthorized listing rejection, download, validation and delete passed. Interrupted staging can strand quota, R03. |
| 5 | Dataset partitioning | VERIFIED | Exact reconstruction, large CSV, record budget, checkpoint offsets, multiline records, malformed data and atomic failure tests. Managed text split into 32 partitions with exact output. Bounded formats and sizes apply. |
| 6 | Persistent distributed queue | VERIFIED | Priority, delayed retries, competing claims, rollback, cancellation, concurrent commits and crash recovery passed on PostgreSQL. Bounded search and single-slot constraints apply. |
| 7 | Sandboxed workload execution | PARTIALLY WORKING | Real pinned containers ran predefined work. Isolation, resource options, unavailable runtime, timeout and cancellation tests passed. A hard kill left a container behind, R04. Host-wide CPU/RAM limits across profiles were not demonstrated. |
| 8 | Adaptive resource-aware scheduling | PARTIALLY WORKING | Four strategy tests and hard eligibility passed. The elastic path bypassed overdue-worker choice in all four, R05. Completion estimates disagree about CPU headroom. |
| 9 | Parallel dataset processing | VERIFIED | Two native workers had overlapping attempt intervals and both committed partitions of one job. No physical-device speedup inference. |
| 10 | Global result aggregation | PARTIALLY WORKING | Correct weighted summaries, sorted runs, image archives, download references, output beyond JSON envelope and both text downloads. A committed invalid local count prevented artifact generation, R01. |
| 11 | Worker failure detection | VERIFIED | Observed BUSY → DEGRADED → SUSPECTED → OFFLINE. Heartbeat suspicion retained ownership. Delayed heartbeat, disconnect and partition tests passed. |
| 12 | Automatic task recovery | VERIFIED | Expired attempt retried and succeeded on a healthy peer. Multiple-failure, rollback, exhaustion, reconnect and simultaneous claim tests passed. No durable reprocessing of completed siblings observed. |
| 13 | Application-level checkpointing | VERIFIED | Seven intermediate checkpoint events across eight logical batches. Publication fault, fallback, binding and stale cursor tests passed. PostgreSQL stores bounded partial output. |
| 14 | Restore on another worker | VERIFIED | Worker two reported one restored batch after worker one died. Logs and attempt history agree. Output matched the reference exactly. Same physical host. |
| 15 | Dynamic ETA | VERIFIED | History, simulation, smoothing, stale snapshot and recovery tests passed. The Docker comparison predicted 5 s with a 2–8 s interval against 4.233 s actual. One sample gives no general accuracy guarantee. |
| 16 | Elastic scaling | PARTIALLY WORKING | Mid-job join, leave, cooldown, flapping, rollback and recovery paths exercised. Actual work split 29/3. Routing preferences can defeat fairness. Only local processes were tested. |
| 17 | Battery-aware scheduling | VERIFIED | Synthetic charging loss, low battery, pause, checkpoint yield, re-admission and ETA tests passed. Missing battery permits initial threshold-only participation. Charging-only requires affirmative charging. No battery was deliberately discharged. |
| 18 | Task leases and fencing tokens | VERIFIED | UUID attempts, increasing per-task ordinals, session replacement, concurrent claims, split brain, deadline during commit and stale checkpoint tests passed. Leases have fixed deadlines. |
| 19 | Duplicate result prevention | VERIFIED | Submission replay returned the same IDs. Exact receipt replay and conflict tests passed. The fault job had exactly one successful attempt. R01 concerns validation of the first accepted value. |
| 20 | Controller restart recovery | VERIFIED | Forced process restart during a live lease preserved cluster identity, the earlier artifact and the checkpoint. Separate database and controller crash tests passed. No storage power-loss drill. |
| 21 | Web dashboard integration | PARTIALLY WORKING | Three Playwright checks against a live controller, event and access tests, lint and clean copied static build passed. Benchmark projection confuses handoff with parallelism, R06. |
| 22 | Desktop worker application | PARTIALLY WORKING | Real Go desktop-mode enrollment, execution and pipe shutdown passed. Three UI cases used a substitute native bridge. Two Rust manager tests passed under the release workaround. Packaged application is stale, R02. |
| 23 | Authentication and security | PARTIALLY WORKING | mTLS, operator checks, signed identity, revocation, stale ownership, verified input and opt-in controls passed locally. Single operator, trusted worker answers and Windows ACL assumptions remain. See R01 and R02. |
| 24 | Installation and deployment readiness | PARTIALLY WORKING | Compose worked on retry. Fresh binaries ran locally. Existing Windows installer fails the dependency release check. No clean installation, Linux native run or supported cross-host controller listener. |

**Totals — 15 VERIFIED, 9 PARTIALLY WORKING.** Each of the 24 feature areas has some working code and fresh evidence. Narrower paths have different outcomes.

| Specific path | Status | Basis |
|---|---|---|
| Rejection of an inconsistent whole-partition result before success | BROKEN | R01 reproduced at the PostgreSQL store boundary |
| Advertised Windows installer matches reviewed dependencies | BROKEN | R02 confirmed by extracting and hashing the embedded worker |
| Automatic abandoned staging reconciliation | NOT IMPLEMENTED | R03, normal cleanup requires a live process |
| Worker consumption of Redis wakeups | NOT IMPLEMENTED | R07, publisher and helper exist without a worker caller |
| Direct multi-machine controller binding through supported configuration | NOT IMPLEMENTED | Both listeners require loopback. This is a deliberate safety boundary. |
| Native Linux worker runtime and hardware sampling | IMPLEMENTED BUT UNTESTED | Linux-specific code exists. Linux workload containers do not exercise a Linux worker agent. |
| Interactive Tauri tray and full installer lifecycle | IMPLEMENTED BUT UNTESTED | This review did not install the bundle or exercise the native tray. |

## Independent end-to-end evidence

The host ran one compiled controller, two independently launched Go worker processes with distinct certificate bundles and state directories, PostgreSQL 17, SeaweedFS S3 and local Docker. Both agents sampled the same Windows computer. These were real processes sharing hardware, disk and Docker, **one physical machine**. The harness supplied no Redis address. The Compose Redis service was healthy. No simulated workers were counted as physical devices.

| Evidence | Observed in the completed run, local time on 15 December |
|---|---|
| Setup | Controller PID 30304, workers one (37284) and two (7844). Fresh disposable schema, ephemeral loopback ports, temporary CA and approvals. One CPU, 128 MiB and one slot per agent. Heartbeat 1 s, suspicion/offline thresholds 3/5, telemetry 15 s, lease 20 s, execution setting 35 s capped by lease, overload threshold 100%, completion-time strategy. These are test settings. |
| Input | Anonymous dataset listing returned 401. Authenticated multipart upload of `blue green blue\n` repeated 4,096 times produced 65,536 bytes. SHA-256 matched `caf6143c2fb09ebbbbdcbbeff2857b007a8c669ef8ac2b8d60f6925b0af208ad`. |
| Parallel job | `373547e6-f1f1-4172-9877-dae3b7bbf3e9` submitted at 01:28:37 with `text.words`, 128 records per partition and checkpoint interval zero. Started worker two after the first completion at 01:28:40. By 01:29:04 all 32 partitions had succeeded with 32 scheduling decisions, no recovery events and overlapping attempt intervals on distinct workers. Worker one committed 29, worker two committed 3. |
| Fault job | `a1246a57-e9af-446b-81b3-611b6b379803` submitted at 01:29:04. One partition of 4,096 records, checkpoint every 512 records. Killed worker one at 01:29:07 immediately after observing the first published checkpoint. |
| Health and restart | At 01:29:09 the controller recorded `lease_retained`. OFFLINE was observed by 01:29:11. Across 16 ETA polls, eligible slots went from two to one and recovering tasks from zero to one. First and last readings had low confidence and no numeric remaining time. Killed the controller and restarted it as PID 27104. By 01:29:12 the same cluster ID and first artifact were readable. |
| Recovery | Retry queued at 01:29:27, reassigned at 01:29:30, recovered at 01:29:35. The first attempt expired. The second resumed from one batch and succeeded. Seven checkpoint **events** were visible. The store retains up to three recent snapshots per task before terminal cleanup. Time from kill to successful result was about 28 s, including lease expiry. |
| Verification | Both submissions were repeated with their original idempotency keys. Each replay returned its original job ID. Both jobs returned exactly `{"blue":8192,"green":4096}` in 26 bytes. Repeated downloads were byte-identical and matched Content-Length, the checksum header and independent SHA-256 `89fce636b08ef61a7b55c870b0495795394bdeeaed44f25b64c5b99186a8cbec`. |

**Reproduction.** Build the three binaries listed below. Use [local TLS](LOCAL_TLS.md) in a temporary directory, two worker bundles, the pinned image and the [managed job API](WORKLOADS.md). POST the text fixture to `/v1/datasets?name=review&format=text`. POST twice per job to `/v1/datasets/{id}/jobs` with the same key per pair, distinct keys between jobs, `max_attempts=4` and `retry_seconds=1`. Use the record and interval values above. Poll `/v1/console/activity?job={id}` for checkpoint and attempt events. Verify overlap by comparing the later start with the earlier end for different workers. For the fault job terminate only the disposable checkpoint owner, then the disposable controller after OFFLINE. Reopen the same database, ports and credentials. Check job state, ETA history, attempt ordinal, restored batches and both artifacts.

The first parallel trial completed the work but failed my byte assertion. My reference added a trailing newline. The word-frequency writer emits a compact JSON object without it. I corrected only the harness and repeated the complete experiment with both parsed and exact byte checks. The store probe initially supplied an empty UUID cursor and failed. I repeated it with the nil UUID used by the REST handler. Neither initial failure is counted as a pass.

## Defects and root causes

P0 means critical loss of isolation or authoritative state. P1 blocks release. P2 means a material reliability, placement or operational issue. P3 means a limited diagnostic or documentation problem. No P0 was demonstrated within this scope.

### R01 · P1 · A successful job can have a permanently unusable result

**Reproduced with a synthetic result and real PostgreSQL.** In a disposable store fixture I submitted an unbatched one-record `text.lines` manifest, registered a fixture worker, claimed and started the task and generated the normal result. I simulated a computation error by changing the count from one to two while keeping the correct record and byte metadata. The envelope parsed, `Store.Record` returned nil and the durable state became `succeeded`. `WriteArtifact` returned `invalid workload`. The corrected receipt was rejected as stale. This was a direct store consistency test. No unauthorized network access was attempted or demonstrated.

[Report](../internal/controller/server.go), [ParseResult](../internal/workload/predefined/run.go) and [Record](../internal/postgres/attempts.go) check the envelope, identity and selected metadata. [Rollup](../internal/postgres/attempts.go) makes success terminal before [the reducer](../internal/workload/predefined/reduce.go) checks the line count. The digest then protects the invalid content from modification. Normal workers produced correct counts in the tested runs.

**Fix first.** Share a bounded operation-specific partition validator between acceptance and reduction. Check known cardinalities, types, output shape, summary invariants and manifest constraints before publishing receipts, including final batch output. Keep rejection transactional and keep stale-write protection intact. Distinguish artifact readiness from task completion for cross-partition errors. Add regression tests for both invalid first reports and later valid reports under the same live lease. Validate existing successes offline and provide an explicit repair or resubmission path. Structural validation cannot prove honest computation.

### R02 · P1 · The documented Windows installer embeds a stale worker

The SHA-256 of `apps/desktop/target/release/bundle/nsis/GRID Worker_0.1.0_x64-setup.exe` was `DF8AF0C6EC39788F2EE3C3C677DDD9EBB30C4FF623B58BDDC2D96754434FB741`, exactly the one in [DESKTOP.md](DESKTOP.md). 7-Zip extracted `grid-worker.exe` without running the installer. It matched both the release sibling and the sidecar in `apps/desktop/binaries/` at `E621E5BA9949690F687D227833EA75300C827BD0F31C1BE47D78220A2AC65564`.

| Go dependency | Installer | Fresh worker | Binary scan advisory IDs on old worker |
|---|---|---|---|
| golang.org/x/net | v0.48.0 | v0.64.0 | GO-2026-6617, GO-2026-6612, GO-2026-6611, GO-2026-6603 |
| google.golang.org/grpc | v1.79.3 | v1.83.2 | GO-2026-6443, GO-2026-6348, GO-2026-6061 |

The old binary scan returned exit 3. The fresh worker and current source scans returned zero findings. [Go's scanner documentation](https://pkg.go.dev/golang.org/x/vuln/cmd/govulncheck) describes the limits of binary analysis. These are dependency findings without proof of exploitability in GRID. The fresh worker digest was `D5AE4BCE35C32AA816AA030B5BE98724F1A9D262AFF060DEA457C207EEFA0184`.

[The native build hook](../apps/desktop/tauri.conf.json) runs [sidecar.mjs](../apps/desktop/sidecar.mjs) when packaging. Changing [go.mod](../go.mod) or building the React UI does not refresh an existing package. **Withhold this installer**, rebuild from reviewed sources, verify the extracted binary in the release pipeline, record hashes and dependency versions together, then perform clean install, opt-in, upgrade, revoke, stop and uninstall tests. Replace the stale documentation reference only after verification.

### R03 · P2 · Interrupted uploads can silently exhaust quota

[Upload](../internal/ingest/service.go) relies on deferred cleanup. [Reserve](../internal/postgres/datasets.go) counts every reserved file, listing shows only ready datasets, and ordinary deletion cannot claim staging rows. In a disposable two-byte quota fixture I closed the pool after a two-byte reservation, reopened it and reapplied migrations. Listing returned zero. Ordinary deletion returned missing and another reservation failed on quota. Explicit staging cleanup restored capacity. This simulates the database state at a crash boundary. No object-store crash was injected.

[ADR 0007](adr/0007-dataset-ingestion.md) already describes the two-store gap. Add upload ownership and expiry, bounded reconciliation of abandoned files and multipart writes, and operator-visible reserved bytes. Test crash points before and after object publication, concurrent uploads, cleanup retries and active upload protection.

### R04 · P2 · Worker termination left an orphaned Docker container

After the fault test, `docker ps -a --filter label=grid.operation` showed a `Created` container. Inspection placed its creation at 01:29:07.178 local time with auto-remove enabled and mounts under the disposable worker one's directory. Its checkpoint log was at 01:29:07.070. The container had never started. I removed only this identified test container and checked that the filtered list was empty.

[Docker execution](../internal/sandbox/docker.go) separates create and start. A process kill can bypass deferred removal between them. [Batch staging](../internal/worker/batches.go) also relies on deferred removal of a temporary copy of the input. The harness removed its temporary directory. Residual user-readable data outside this test was not established.

Use per-installation ownership labels, a private staging root and startup reconciliation restricted to provably abandoned resources. Do not prune another user's containers. Test forced loss during create, start, output capture and cleanup, including concurrent profiles and restart.

### R05 · P2 · Elastic dispatch bypasses the configured fairness decision

A deterministic in-process [scheduler](../internal/scheduler/) probe used two compatible idle workers, each with one free CPU, 128 MiB free, one slot and reliability 1. Worker B had waited 60 s against a 20 s threshold. One 1,024-byte pending task required 0.1 CPU and 64 MiB and preferred A. For each of round robin, least loaded, weighted and completion time, `Choose` selected B with the override. `Dispatch` returned no task to B and gave A the task with eligible count two and override false.

[Elastic dispatch](../internal/scheduler/elastic.go) scores preferred and stolen work with a singleton pool, later replacing the eligible count with the fleet count. A zero-gain steal cannot help B. [PostgreSQL placement](../internal/postgres/elastic.go) uses this path for pending work. The [fairness setting](SCHEDULING.md) implies precedence that does not hold across preferences. This example demonstrates a bypass, without establishing infinite starvation. The observed 29/3 split alone cannot establish unfairness.

Also, [Choose](../internal/scheduler/policy.go) predicted 1.07 s for both a 0.1-free-CPU and a 1.0-free-CPU candidate on a 16 MiB task using defaults, picking A by ID. The elastic service model scales compute by CPU headroom. The models disagree. No slowdown was measured in that probe. The bounded eight-job search in [store.go](../internal/postgres/store.go) also merits load tests when several preferred jobs block a poller.

Apply a documented fairness rule before honoring stale hints, preserve cooldown and transfer constraints, report both eligible and scored populations, and share a calibrated cost model. Test the complete dispatch and persistence path under sustained competing jobs and slow peers.

### R06 · P2 · A sequential retry qualifies as a distributed benchmark

The real benchmark endpoint returned workers/partitions of 2/1 for the recovery job and 2/32 for the parallel job. The first job in this comparison had a single partition, an expired attempt and a later success. [benchmarksSQL](../internal/postgres/console.go) counts distinct workers with a start or success. [The web comparison](../apps/web/app/insights.tsx) selects distributed candidates using worker count greater than one. A matching single-worker baseline could turn a serial handoff into a misleading speedup comparison. No such speedup is reported here.

Show participating workers, peak simultaneous execution on distinct workers, successful partitions and retries separately. Require overlapping useful work for parallel comparisons and segregate fault runs. Use explicit host inventory before describing a comparison as multi-machine. Add the one-partition recovery case as a dashboard integration fixture.

### R07 · P3 · Redis acceleration has no production consumer

[The engine](../cmd/controller/engine.go) publishes notifications. [Subscribe](../internal/notify/redis.go) has no production caller. [Worker polling](../internal/worker/execution.go) waits two seconds after an empty response. The PostgreSQL console listener serves a separate purpose. The statement in [ARCHITECTURE.md](ARCHITECTURE.md) that Redis can wake workers overstates the connection. That diagram also reuses node D for the desktop and Redis and describes the image only as a line counter.

Document polling as the active implementation. If low-latency wakeups are needed, connect a bounded controller-side notification path with fallback polling and test loss and duplication. Keep PostgreSQL authoritative and keep Redis credentials off workers.

### R08 · P3 · Compose readiness can fail during slow database recovery

The first `docker compose up -d --wait` exited with PostgreSQL unhealthy while its persisted data directory was syncing during recovery. PostgreSQL subsequently became healthy and the same command succeeded without resetting volumes. [compose.yaml](../compose.yaml) allows 20 probes at three-second intervals for PostgreSQL. Review the startup grace period and document how to distinguish recovery from a persistent failure. Exercise a slow persisted volume in setup tests. This is an observed bootstrap failure, with no evidence of lost committed jobs.

### R09 · P3 · Sandbox logs label other adapters as the line counter

At 01:29:06 the worker logged `execution started` for `text.words`, then logged isolation and completion as `dataset.lines.v1`. [createArgs and collect](../internal/sandbox/docker.go) use the constant line adapter for both the Docker label and log operation. Pass the validated operation name and a correlation ID through these diagnostics. Test two different operations without logging input, raw output, leases or credentials.

## Test commands and results

These checks used the existing local toolchains, installed dependencies and Docker engine. Commands below omit local path setup, output redirection and secret values. The normal suite used `GRID_TEST_CLUSTER=true`, a disposable schema per database fixture via `GRID_TEST_DATABASE_URL`, `GRID_TEST_WEB=true`, local `GRID_TEST_CHROMIUM`, and `GRID_TEST_IMAGE_ID` pinned to `sha256:98cbb49997ad326e1b4c49666b93be77fc6dafd2d22cd0ea880ae118ce04ea94`. `GRID_BENCH=verify` and `GRID_BENCH_RUN=all-2961642095` selected existing evidence. No credentials are required in command arguments.

| Command or check | Result in this review |
|---|---|
| `docker compose config -q`, `docker compose up -d --wait` | Configuration passed. First readiness failure and successful repeat recorded in R08. PostgreSQL, Redis and SeaweedFS became healthy. |
| `go vet ./...`, `go mod verify`, `gofmt -l cmd internal` | Vet passed, modules verified, no unformatted paths. |
| `go test -p 1 -count=1 -timeout 300s -v ./...` | **145 top-level tests passed, zero skips, zero failures**. Includes upgrade, real PostgreSQL concurrency, object storage, real Docker, controller, desktop-mode Go agent and console integration. Packages without test files contribute no passes. |
| Race command below | **44 selected top-level tests passed, zero skips, no race diagnostic**. Overlaps the 145. This was a selected run. |
| `TestGRIDBench` in the full run | Verified 45 existing runs and seven fixture sets. No fresh 1–4-worker benchmark was run. |
| `npm.cmd run lint`, `npm.cmd --prefix .tools/proto1-review/web run build` | Lint passed. Static Next.js 16.5.1 build passed in an isolated copy of web app and config. Three Playwright checks within `TestConsoleBrowser` passed against a real controller using the existing static export. |
| `npm.cmd run build:desktop`, `npm.cmd run test:desktop` | TypeScript/Vite passed. Three Playwright UI tests passed with a simulated Tauri bridge. `TestDesktopAgent` separately ran the real Go process. |
| `cargo test --locked --manifest-path apps/desktop/Cargo.toml` | **Failed**, exit 101. Tauri 2.13.1 build script exited with Windows status 0xc0000005 under the GNU toolchain. |
| `cargo test --release --locked --manifest-path apps/desktop/Cargo.toml` | **Two passed** with the documented local Clang/LLD wrapper, release optimization level 1 and three build jobs. No installation or native GUI smoke run. |
| `npm.cmd audit --json`, `govulncheck ./...`, `govulncheck -mode binary .tools/proto1-review/worker.exe` | Zero reported findings on those inputs. No fresh RustSec or image-layer vulnerability scan. |
| `7z e <installer> grid-worker.exe -o.tools/proto1-review/package -aos`, `Get-FileHash`, `go version -m`, `govulncheck -mode binary apps/desktop/binaries/grid-worker-x86_64-pc-windows-gnu.exe` | Extracted and compared hashes. Seven advisory matches on the identical older sidecar, R02. |
| `go build -trimpath -o .tools/proto1-review/<name>.exe ./cmd/<name>` for controller, worker and grid-cert | Compiled independent native executables for the process test. |
| `python -u .tools/proto1-review/processes.py`, `go run .tools/proto1-review/probe.go`, `go run .tools/proto1-review/storeprobe.go` | Temporary audit tools under ignored `.tools/proto1-review/`. The procedure and fixtures above describe their behavior independently of these local files. E2E passed on repeat. Store and scheduler probes reproduced R01, R03 and R05. |
| `docker compose down --timeout 60` | Successful shutdown. Disposable schemas and test uploads removed. Named volumes retained. |

The race run used Windows UCRT64 GCC with `CGO_ENABLED=1`, the test database, cluster and image settings, and this selector.

```powershell
go test -race -p 1 -count=1 -timeout 240s -v ./internal/controller ./internal/worker ./internal/hardware ./internal/sandbox ./internal/config ./internal/postgres ./cmd/controller -run 'Concurrent|Recovery|Fencing|SingleOwner|InputRechecks|Authentication|Revocation|LeaseOwner|RegistrationReconnect|ParticipationChanges|ChargingLoss|StalledInput|VerifyBeforeWorker|PublicFeed|Idempotency|Quarantine|InventoryEnvironment|StorageTransport|LocalSettings'
```

## Consistency, security and remaining coverage

- **Ownership and recovery.** [ADR 0020](adr/0020-execution-consistency.md), [claim](../internal/postgres/store.go), [attempts](../internal/postgres/attempts.go) and [checkpoint writes](../internal/postgres/checkpoints.go) align on the main path. Claims take the registration and job locks, persist ownership and the attempt in one transaction, and increment a per-task ordinal. Reports check the registration, lease, attempt, ordinal, task and database clock. A matching receipt can be acknowledged again. A replacement session fences its predecessor. A checkpoint cursor pins the prefix within an attempt. A new claim can choose an earlier valid prefix if necessary. Suspicion is separate from expiry. Computation can repeat and retries can be exhausted. The observed guarantee is a single accepted outcome under these checks, with no exactly-once execution claim. R01 limits what that outcome proves.
- **Concurrency and liveness.** No deadlock, race diagnostic or conflicting accepted result surfaced during these runs. This does not rule out rare interleavings. Fixed leases bound work and cannot be renewed by the ownership watchdog. A restored worker fetches the whole partition before skipping committed batches. Repeated timeouts can consume the retry budget. The agent advertises one CPU slot, the scheduler clamps slots to one and Docker sets one CPU. Higher settings are ceilings. Multiple profiles on one host have no aggregate admission guarantee. Capacity and host overhead need measurement under competing workloads.
- **Backpressure and retention.** Uploads and controller result generation have admission limits. Partition, batch, envelope and artifact constraints apply. Bounded response histories do not bound total persisted jobs, attempts and receipts. [Console overview](../internal/postgres/console.go) includes every active job and the entire worker registry. Long-running growth, query cost and temp-disk exhaustion need soak tests, retention rules and observability. R03 and R04 are confirmed cleanup gaps.
- **Security boundaries.** [Configuration](../internal/config/config.go) requires loopback HTTP and RPC listeners. Compose publishes database, Redis and S3 on loopback. Worker RPCs use verified mTLS. Development HTTP uses a shared operator bearer credential and includes a deliberately limited public progress projection. Authentication cannot provide per-user dataset separation here. Protect the signing key, operator token, worker bundles, database, local object credentials, Docker access and temporary plaintext under separate accounts and ACLs. Neither local enrollment nor the installer establishes a remote trust distribution system.
- **Isolation and owner controls.** The local Docker policy pins an image, drops capabilities, runs as UID 65532 with no network, read-only inputs and root filesystem, bounded memory, process count and output tmpfs. No Docker socket mount was seen. The worker itself needs Docker authority. The controller relies on reported limits and the honesty of enrolled agents. Worker consent, pause, charging restrictions and graceful shutdown were tested under controlled conditions. Pause can drain existing work. Hard interruption and revocation cannot retract bytes already delivered. Physical enforcement, independent OS accounts, revocation under prolonged network loss and hostile peer isolation remain unverified.
- **Placeholders and measurements.** Source searches and runtime traces found no evidence that production execution uses fake workers or fixed benchmark results. The simulated bridge, replay evidence and synthetic telemetry are test inputs. Throughput, benchmark, network and startup estimates in the scheduler have hardcoded cold-start assumptions. Their values should be identified as priors wherever exposed. R06 shows how real data can still mislead. R07 is disconnected code. The review cannot rule out every unreachable branch.

## Recommended order and Prototype 2 gate

1. **Hold the package now and close R01 and R02.** Add permanent invalid-output regression tests. Verify both source and final packaged artifacts after every build. Review older successful jobs for unreadable artifacts.
2. **Recover cleanly from process loss.** Address R03 and R04 and run repeated kill/restart drills at every upload, Docker and publication boundary. Add disk-pressure, database-outage and backup/restore tests. Fix bootstrap guidance in R08.
3. **Make placement and measurements trustworthy.** Resolve R05 and R06, clarify Redis behavior and correct log labels. Test fairness through the database with multiple queue depths and simultaneous recovery. Separate sequential retries from concurrent work and measure sustained host load, recovery and ETA error distributions.
4. **Meet the [Prototype 1 exit criteria](ROADMAP.md).** Design and review authenticated private-network provisioning before changing listener scope. Exercise separate Windows and Linux machines, clean installation, hardware constraints, worker refusal, key rotation, real network partitions and three- and four-device workloads. Verify all workload classes under independent process failures. Re-run the full race suite and scan Rust dependencies, container layers and packaged artifacts. The earlier benchmark archive cannot supply these missing measurements.
5. **Keep general remote execution disabled.** Prototype 2 requires reviewed signed stateless packages, explicit grants for inputs, outputs, filesystem and network access, and independently tested isolation, quotas, revocation and per-node identity on each supported OS. The dataset allowlist, loopback trust model and container tests do not meet that bar. No host shell or arbitrary execution extension should ship on the present evidence.
