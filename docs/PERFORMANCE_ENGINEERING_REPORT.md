# GRID Prototype 1 performance engineering report

15 December 2026 · Phase 28 · Windows amd64

**Decision. Proceed to controlled private-LAN trials. Keep Prototype 2 on hold.** The strongest end-to-end result is for an opt-in text profile. On a 2 MiB input it reduced median submission-to-download time from 13.326 s to 7.170 s across three paired trials. The ordinary four-partition runs showed mixed scaling. Two local agents took longer than one on CSV filtering and sorting. Real multi-machine throughput, the crossover dataset size and the cost of a slow network remain open questions.

## Evidence and limits

The [70 local measurements in CSV](benchmarks/windows-perf-2026-12-15.csv) contain both 29-job matrices and the 12 sizing jobs. Each row includes the fixture and verified output digests. The sizing rows use the scale harness with custom requests. Their ETA summary fields are empty because those runs did not use the matrix forecast summarizer. A blank speedup means no eligible matched comparison. The sort follow-up is reported separately.

- Reviewed [project state](PROJECT_STATE.md), [the independent audit](PROTOTYPE_1_AUDIT.md), [the fix report](PROTOTYPE_1_FIX_REPORT.md), [physical trial status](BENCHMARK_RESULTS.md) and the [execution consistency rules](adr/0020-execution-consistency.md). No Git HEAD existed. Baseline evidence comes from measurements before the application edits and retained Go test binaries. There is no pristine Git revision to check out for the original UI.
- **Measured locally.** Intel Core i5-12450HX, 12 logical CPUs, 25,463,480,320 bytes RAM, Go 1.27.5, local PostgreSQL, SeaweedFS S3 and Linux containers on Docker Desktop. The workload image was pinned to `sha256:19b5d08e72ba5cccbec8eb58efe9fc8b2e0c8c550a64f738a9bd811cd114aa63`. The same-host Go agents ran in goroutines, each with its own enrolled identity, TLS channel and sandbox executor. One task at a time per agent. Hardware profiles, membership changes and failures were injected. No external worker computers participated.
- **Protocol.** Local report directories under `.tools/benchmarks` were `all-1603171836` before and `all-18432111` after. Each completed 29 runs across seven fixture sets. The interrupted intermediate attempt is excluded. Checked all 29 pairs for matching scenario, operation, source, reference and artifact SHA-256. Each run also checked independent reference bytes. Four partitions, 2,045 rows or four images, 100 ms launch stagger, completion-time policy, one matrix trial per version. The [older eight-partition sweep](benchmarks/windows-local-2026-12-15.md) includes three and four agents and is a separate experiment.
- **Interpretation.** Wall time runs from submission through artifact download. Upload and initial engine probes are separate. Execution, transfer, claim and publication intervals overlap. CPU is sampled host-wide utilization, RAM the sampled host peak. Neither isolates container usage or catches every spike. Payload totals count recorded worker input bytes only. Process RSS, block-device counters, TLS framing and physical LAN bytes were not measured. Other local work overlapped portions of both sweeps, including profiling before and a browser build after. Treat single-run differences as observations. The isolated alternating tests and repeated sizing comparison carry more weight.
- **Simulation.** Policy traces model service times. The browser registry uses generated data. Neither produces operational cluster metrics. Complexity and extrapolations below are analytical.

## Where the time went

### Ingestion and staging

The original CPU profile sampled 2.86 CPU seconds in the 8 MiB validation cases. Buffered `ReadRune` accounted for 79.02% cumulatively. [Validation](../internal/ingest/validate.go) now scans buffered ASCII directly and decodes complete multibyte sequences, retaining incomplete tails for refill. It still rejects malformed UTF-8 and forbidden controls and propagates I/O failures. The two-version test ran four alternating rounds with retained binaries, 250 ms per benchmark, reversing the order every round.

| Validator | Before MB/s | After MB/s | Allocation per pass |
|---|---:|---:|---:|
| 8 MiB ASCII | 178.73 | 540.20 | 4 KiB |
| 8 MiB Unicode | 190.48 | 435.26 | 4 KiB |

Separate five-sample medians in the broader sweep were 131.02 → 511.91 MB/s for 64 KiB ASCII, 63.26 → 131.82 for 8 MiB CSV and 60.19 → 151.97 for 8 MiB JSON Lines. CSV still allocates about 7.46 MB cumulatively per pass for this input. The scanner is linear in bytes with a fixed buffer. Structured formats still receive a second semantic pass.

The [service probe](../cmd/controller/performance_stages_test.go) timed multipart parsing through publication against disposable PostgreSQL and real object storage. The input was prepared in memory outside timing. Independent medians of five uploads follow. PUT includes reading the temp file. Verification includes the lazy GET and digest check. Each published dataset was checked and removed.

| Text input | Total ms | MiB/s | PUT ms | Readback ms |
|---|---:|---:|---:|---:|
| 64 KiB | 27.90 | 2.24 | 5.10 | 3.52 |
| 2 MiB | 93.03 | 21.50 | 41.07 | 18.75 |

The separate cached filesystem benchmark for creation, writing, hashing, validation and removal took 1.09 ms at 64 KiB and 8.55 ms at 2 MiB, with about 5 KiB allocated per pass. It did not force a disk flush. Staging writes one copy while hashing and rereads it for validation and upload. The measured cost of readback does not justify skipping integrity verification or changing the quota transaction.

### Partitioning and batching

The existing 250,000-record in-memory planning benchmark measured CSV 91.65 → 51.26 ms, JSON Lines 91.12 → 56.03 ms and text 27.02 → 18.67 ms. The general planner was unchanged. These uncontrolled shifts illustrate timing noise and are excluded from claimed savings. Afterward, CSV allocated 4.03 MB per pass, JSON Lines 76 KB and text 71 KB. The parser still has about one allocation per multiline CSV row. Planning is linear in input plus repeated headers, with bounded record buffers and a manifest that grows with partitions and batch boundaries.

**Implemented an opt-in [throughput profile](WORKLOADS.md#optional-throughput-profile).** Only `text.stats` and `text.lines` with explicit `checkpoint_records: 0` qualify. They have bounded summaries. Target bytes are `clamp(ceil(dataset_bytes / 8), 128 KiB, 1 MiB)` with a default 10,000-record cap. Explicit positive caps win. The target is a heuristic tested at two sizes, not a fitted optimum. It depends on immutable metadata, so changes to fleet membership cannot change the plan mid-retry. Ordinary requests retain their existing checkpoint policy, record caps and target. No worker process or sandbox is shared across tasks.

[Live sizing test](../cmd/controller/performance_sizing_test.go), two agents, 128 bytes per line, alternated order over three trials, no intermediate saves in either arm. All twelve artifacts matched independent text statistics. Each cell with multiple wall times is in trial order.

| Input | Plan | Tasks | Times in seconds | Median records/s | Median claim total ms | Median CPU % | Median peak RAM % |
|---|---|---:|---|---:|---:|---:|---:|
| 64 KiB | Default | 1 | 1.108, 1.019, 1.095 | 467 | 51 | 79.3 | 68.9 |
| 64 KiB | Throughput | 1 | 1.014, 1.024, 0.994 | 505 | 33 | 77.3 | 69.0 |
| 2 MiB | Default | 17 | 15.635, 13.233, 13.326 | 1,229 | 735 | 78.7 | 71.8 |
| 2 MiB | Throughput | 8 | 7.170, 9.891, 6.399 | 2,285 | 372 | 82.7 | 72.1 |

Small jobs had identical task counts and only one contributor. At 2 MiB the median wall reduction was 46.2% with the same 2,097,152 worker input bytes. Median transfer totals were 530 and 523 ms. Fewer launches and claims explain the mechanism. The experiment changes the byte target and record cap together. It cannot isolate their individual effects. Larger partitions increase retry cost, can exceed the target by a record and may leave more slots unused. A fixed fleet-wide default change would be premature.

### Scheduling and durable claims

The allocation profile attributed 10.91 GB of 10.92 GB cumulative sampled allocation to `Policy.Choose` over repeated calls. [Scoring](../internal/scheduler/policy.go) now sums eligible capacity and then selects the winner without materializing a candidate array. It computes the weight denominator once. Ordered input takes O(W) time and O(1) extra space. Unordered callers still get a sorted private copy, O(W log W) time and O(W) space. Resource rejection, fairness, tie order and service formulas remain in force.

| Strategy | 128 workers before µs | After µs | Simulated nine-task makespan before and after |
|---|---:|---:|---:|
| Round robin | 38.82 | 19.46 | 8.00 s |
| Least loaded | 41.40 | 21.29 | 8.00 s |
| Weighted resource-aware | 40.95 | 25.53 | 23.91 s |
| Estimated completion time | 38.80 | 22.80 | 23.91 s |

The alternating binary measurements dropped from 49,152 B and one allocation per ordered decision to zero for all strategies. Simulated workers had different links and compute rates. A locally favorable placement can leave a large later task with a slow link. The model does not guarantee an optimal makespan. The separate elastic trace went from 114 simulated seconds static to 66.5 with ten steals. Neither trace is an observed LAN ranking. Eligibility, deterministic ordering and bounded fairness have tests. In the final ordinary two-agent sweep the split was 3 to 1 on each four-task job. Short trials cannot establish long-term fairness.

The [PostgreSQL probe](../internal/postgres/performance_test.go) ran 64 pending tasks on one parent, without adaptive scoring, network RPCs or sandbox work. Pollers recorded successful results immediately and waited 1 ms after an empty claim. All 64 distinct tasks succeeded in each case.

| Pollers | Acquire p50 ms | p95 ms | Empty polls | Claims with completed reports/s |
|---:|---:|---:|---:|---:|
| 1 | 12.41 | 19.32 | 0 | 33.65 |
| 4 | 11.10 | 20.70 | 508 | 41.85 |

Acquire measures the client-observed transaction including pool and database round trips. The isolated ready-task query used `tasks_ready` with two shared buffer hits and 0.036/0.035 ms execution time under `EXPLAIN (ANALYZE, BUFFERS)`. Most observed latency is elsewhere. Empty polls are consistent with contending for one parent but are not a lock-wait counter. The data does not support another index or relaxing parent-first serialization. Measure full worker-selection statements and wait events at larger queue depths before tuning polling or transactions.

### Worker execution and scaling

One engine startup including Docker and image checks plus two sandbox probes took 1.417 s. Five one-line, one-CPU, 128 MiB executions with the running engine took 595, 629, 626, 611 and 609 ms. This is an estimate of fixed per-task cost including staging, container creation, execution, result handling and cleanup. It does not isolate the kernel's startup time. The isolation checks and per-task teardown remain. No background participation or additional slots were enabled.

**Observed ordinary jobs.** Direct milliseconds measure the same reviewed inputs through the local adapter and reducer without orchestration. Direct execution is a test reference only. The four wall columns are seconds including all cluster overhead after upload. Rate counts records or images per second for the final two-agent trial. Speedup is matching one-agent wall time divided by two-agent wall time. Efficiency divides speedup by two. Both agents contributed and overlapped in all seven final ordinary cases.

| Operation | Direct ms | Before 1 | Before 2 | After 1 | After 2 | Rate | Speedup | Efficiency |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| CSV filter | 6.82 | 4.597 | 4.435 | 4.295 | 4.437 | 460.88 | 0.968× | 48.4% |
| CSV aggregate | 9.08 | 4.552 | 4.341* | 3.457 | 3.365 | 607.71 | 1.027× | 51.4% |
| CSV sort | 29.72 | 4.293 | 3.471 | 3.956 | 5.775 | 354.08 | 0.685× | 34.3% |
| JSON Lines transform | 17.60 | 4.557 | 3.364 | 3.969 | 3.367 | 607.45 | 1.179× | 59.0% |
| Text words | 3.95 | 4.861 | 4.173* | 3.669 | 3.347 | 610.97 | 1.096× | 54.8% |
| Image resize | 9.77 | 4.358 | 2.947 | 3.969 | 2.752 | 1.45 | 1.442× | 72.1% |
| Image compress | 10.16 | 4.474 | 2.650 | 3.649 | 2.846 | 1.41 | 1.282× | 64.1% |

An asterisk marks only one contributing agent despite two configured. The CPU-intensive image cases parallelized better here than the short streaming filter. For these small trusted fixtures, local processing took milliseconds while the distributed path took seconds. For a GRID job with short CSV tasks a single sandboxed agent may be preferable. Sorting's two-agent time increased by 2.304 s between matrices. Claim RPC totals rose from 211 to 356 ms and transfer totals from 94 to 101 ms. Those shifts alone cannot explain the difference. Recheck with repeated trials on idle hosts before attributing it to code. There is no evidence for a universal speedup.

**Sort follow-up.** After the other tests finished, three alternating pairs used fresh controller schemas and the same four-partition fixture. One agent took 3.6030, 3.6061 and 3.9159 s. Two agents took 2.9250, 3.7449 and 2.9466 s. Both agents contributed and overlapped in every pair. All six artifacts passed verification. The ratio of medians is 1.224× with 61.2% parallel efficiency. The second pair still favored one agent. The 5.775 s observation did not recur. This checks current scaling, without establishing a causal before/after effect.

**Heterogeneous profiles.** The two agents reported synthetic 600 and 300 MiB/s benchmarks with 128 and 256 MiB RAM respectively. The latter had 200 ms added before each execution. Both share the same silicon. The capacity column reports observed processing rate divided by 1.5 fast-agent equivalents, derived from 600/600 + 300/600. These weights model CPU capacity only. They exclude shared contention and injected delay. Speedup compares with the ordinary one-agent control, whose benchmark was unspecified. A physical normalized efficiency needs separate calibrated runs for each device.

| Operation | Before s | After s | Fast / slow tasks | Speedup | Efficiency | Records or images/s per modeled fast equivalent |
|---|---:|---:|---:|---:|---:|---:|
| CSV filter | 2.925 | 3.713 | 4 / 0 | — | — | 367.21 |
| CSV aggregate | 2.843 | 2.753 | 3 / 1 | 1.256× | 62.8% | 495.18 |
| CSV sort | 2.758 | 2.868 | 3 / 1 | 1.379× | 69.0% | 475.32 |
| JSON Lines transform | 2.867 | 2.549 | 3 / 1 | 1.557× | 77.9% | 534.83 |
| Text words | 3.443 | 2.742 | 3 / 1 | 1.338× | 66.9% | 497.25 |
| Image resize | 3.348 | 2.554 | 3 / 1 | 1.554× | 77.7% | 1.04 |
| Image compress | 2.654 | 3.357 | 3 / 1 | 1.087× | 54.3% | 0.79 |

Across the 14 ordinary jobs, median mean host CPU went from 87.4% to 83.4%, and the highest sampled RAM from 70.8% to 68.2%. In the seven mixed jobs those measures went from 76.9% to 75.7% and 70.0% to 68.1%. The mixed run followed the homogeneous one with warm services. Its times do not show that delaying a worker helps.

### Network and locality

- Ordinary jobs recorded 690,402 worker input bytes in each matrix. Median per-job transfer duration summed across attempts went from 83.0 to 67.3 ms. This includes object access, integrity checks and authorization. The median of each job's mean successful claim RPC went from 50.76 to 42.92 ms. The microsecond policy savings are only a fraction of that path. Each worker already reuses its gRPC connection while connected.
- [Coalesced reads](../internal/partition/read.go) join strictly adjacent spans in the same file. The first CSV header and body now require one range instead of two. Later gaps still require separate reads. In-memory medians for 32 rows went from 1.975 to 1.392 µs and 4,096 rows from 65.92 to 63.74 µs. Each used 12 allocations instead of 18. Payloads stayed at 457 and 57,353 bytes respectively. This saves a storage request, not payload bytes. Size, overlong-response and digest checks stay in place.
- [Codec experiment](../internal/transport/performance_test.go), median of five 64 KiB protobuf round trips, reused gzip state. Repetitive text changed from 65,540 bytes and 59 µs to 242 bytes and 275 µs. Seeded high-entropy data changed from 65,540 bytes and 59 µs to 65,570 bytes and 107 µs. These are codec-only costs. Keep compression off until measured link savings exceed the CPU cost on actual devices.
- The controller is the sole verified input source. Workers have no persistent, authenticated cache inventory, so the scheduler cannot reliably prefer a local replica. The existing worker fetches a partition once for multiple batches. Recovery still downloads the whole partition to verify it, including the prefix already processed. The network fault used 81,193 bytes versus 64,939 stable. Suffix-only recovery would need independently authenticated range digests and compatibility rules. Do not bypass full verification, the active attempt check on each chunk, or cleanup for speculative cache hits.

### Checkpoints, recovery and ETA

At 256 records per batch, four text partitions produced four intermediate checkpoints and four additional sandbox executions. On one agent wall time changed from 4.861 to 8.373 s in the baseline and 3.669 to 7.555 s after. Final checkpointer RPC time totaled 166 ms, just part of the 3.886 s increase. On two agents the final times were 3.347 and 5.758 s, with 157 ms of publication calls. Recorded input bytes stayed equal.

The local checkpoint benchmark for 1,000 JSON records measured 4.96, 19.50 and 67.93 ms at 500, 100 and 50 record intervals. Cumulative encoded checkpoint bytes were about 10,908, 98,126 and 207,161. These include cumulative prefixes and omit PostgreSQL storage amplification. Rewriting a growing prefix can require quadratic cumulative bytes in batch count for constant-sized batches. The existing cap is 64. Keep recovery defaults and immutable snapshots until a measured replay budget supports another choice.

**Fault runs with actual Docker execution and simulated events.** Recovery is time from injected event to replacement lease, including waiting for valid ownership. The fault suite uses 12-second leases. Each non-join row restored one batch. Restore time is the recorded attempt restoration metric, separate from input download. All outputs matched.

| Event | Wall before / after s | Recovery before / after s | After restore ms | After ETA interval hits |
|---|---:|---:|---:|---:|
| Shutdown | 15.899 / 16.801 | 13.536 / 14.940 | 1.68 | 32/34 |
| Reconnect | 20.885 / 20.687 | 18.923 / 18.845 | 2.09 | 39/41 |
| Mid-job join | 5.082 / 5.093 | — | — | 9/9 |
| Interrupted link | 21.399 / 21.482 | 19.446 / 19.614 | 1.66 | 39/40 |
| Battery drain | 7.096 / 7.505 | 5.029 / 5.587 | 2.43 | 14/14 |
| Controller restart | 18.787 / 18.992 | 16.966 / 16.983 | 1.48 | 36/37 |

The join finished with two overlapping contributors, compared with 7.555 s for one stable checkpointed agent and 5.758 s for two stable agents. This one trace cannot rank join timing. The [ETA model](../internal/eta/model.go) smooths service duration and throughput with alpha 0.3. Across ordinary jobs, the sample-weighted point MAE was 0.470 s before (16 forecasts) and 0.565 s after (10). Ranges covered 110/112 and 101/105 observations. Mixed coverage was 42/42 and 39/39. Event coverage was 165/171 and 169/175. Only the join emitted a point forecast among the six final event runs, with 0.671 s absolute error. No point-error score is available for the other failures. The ordinary Docker history test separately predicted 5 s with a 2–7 s interval for 4.175 s observed. Preserve confidence gating. There are too few independent samples to tune the smoothing factor.

### Aggregation and downloads

The [merge benchmark](../cmd/controller/bench_fixtures_test.go) prepares immutable numeric CSV sorted runs outside timing. It verifies the resulting artifact against a stable single-machine sort, including equal keys and quoted line breaks. Four runs (2,045 records) took 13.48 ms and allocated 2.88 MB cumulatively. Sixteen runs (8,189 records) took 53.71 ms and allocated 12.53 MB. These measurements increase both records and fan-in. They include spill-file work and a test output buffer. They do not measure peak live heap. The reducer's heap merge is O(N log P) for N records in P runs, with O(P) cursors, bounded per-part input and disk proportional to the encoded runs.

The ordinary median artifact generation and download time across seven operations and two configurations was 18.76 → 20.53 ms. Final sort downloads took 22.17 and 32.76 ms for one and two agents. Given the much larger sandbox cost and verified stable output, keep the streaming merge. Before raising result caps, profile JSON run encoding, temporary disk pressure and output retention.

### Web console

Five before and five after Chromium runs used a 1,000-worker synthetic response of 163,203 JSON bytes. At connection the full overview reads fell from two to one. [Login](../apps/web/app/page.tsx) checks the authenticated cluster metadata endpoint first. The [registry](../apps/web/app/network.tsx) renders 24 workers per page and memoizes filtering across unchanged snapshots. Search still covers all workers, and deep links select the correct page. The topology already limits the visible graph to six nodes.

| Metric | Before | After |
|---|---:|---:|
| Registry descendants | 9,007 | 232 |
| Document elements | 9,267 | 492 |
| Median last overview interception to observed registry | 241.2 ms | 113.6 ms |

The timing includes test-driver and browser work. It is not a React render duration. The [browser regression](../apps/web/tests/registry.spec.ts) also delivered 100 refresh frames together and observed one additional overview read, with the selected worker's health updated. Three repeated burst runs passed. Existing event coalescing is 600 ms with periodic reconciliation. Data transport and filtering still scale linearly with cluster size. Pagination bounds mounted rows but cannot shrink the live overview itself. Measure actual SSE traffic before adding incremental server snapshots.

## Reproduction and verification

Use [the benchmark prerequisites](BENCHMARKS.md#run-locally) with a disposable database, local object settings, an approved image ID and `GRID_TEST_CLUSTER=true`. Keep unrelated workloads off the test machine. Run these commands from the repository root in PowerShell with Go on PATH. Logs, profiles, generated inputs and full benchmark exports stayed under ignored local directories. The test code and this report are portable.

```powershell
go test -p 1 -run '^$' -bench 'Benchmark(ValidateDataset|StageText|Plan|Images|StreamCSV|Policies|JobSimulation|ElasticScaling|TransferEncoding|Checkpoint|SingleMachineMatched|GlobalSortMerge)$' -benchmem -benchtime=350ms -count=5 ./internal/ingest ./internal/partition ./internal/scheduler ./internal/transport ./internal/checkpoint ./cmd/controller

$env:GRID_BENCH='all'
$env:GRID_BENCH_AGENTS='2'
$env:GRID_BENCH_PARTITIONS='4'
$env:GRID_BENCH_TRIALS='1'
go test -count=1 -timeout 10m -v ./cmd/controller -run '^TestGRIDBench$'
$env:GRID_PERF_SIZING='true'
go test -count=1 -timeout 8m -v ./cmd/controller -run '^TestPerformancePartitionSizing$'
$env:GRID_PERF_SORT='true'
go test -count=1 -timeout 5m -v ./cmd/controller -run '^TestPerformanceSortScaling$'
$env:GRID_PERF_STAGES='true'
go test -count=1 -p 1 -v ./cmd/controller ./internal/postgres -run '^TestPerformance(Stages|Queue)$'
npm.cmd run lint
npm.cmd run build
npm.cmd test -w apps/web -- registry.spec.ts --repeat-each 5
```

The first command is a consolidated rerun recipe. Actual baseline planning, image, strategy, trace, direct and checkpoint runs used four 250 ms samples. Initial validation and CSV stream measurements and final microbenchmarks used five 350 ms samples. The controlled comparison rebuilt the edited packages with `go test -c` and alternated retained original and current binaries with `-test.run=^$ -test.benchmem -test.benchtime=250ms` for large text and all four policies. Profiles used Go CPU and allocation profiles with `go tool pprof -top` and `-alloc_space`. Use a fresh shell for the full suite to avoid unintentionally running long opt-in comparisons.

### Verification record

- The full matrices took 202.71 s and 196.75 s at the test level. These are suite durations, not estimates of overall speedup. The paired text test passed in 82.25 s. The final stage probes passed with disposable schemas. The ordinary and event traces include real lease, recovery and artifact verification.
- The initial baseline command had a malformed output argument. The corrected run passed. Early sizing instrumentation used an unsupported evidence scenario and was corrected to use the existing scale contract. An initial registry test syntax error was corrected. Two post-edit browser trials timed out on the missing-focus crash before the registry default and page guard were fixed. All five post-fix trials passed.
- The first stage probe omitted the sandbox deadline and compared a job with the task terminal state. The corrected test supplies a 30 s deadline and verifies job success and all 64 task results. The first build of the stage test also needed a string literal correction. The later sort probe initially formatted a nullable timing directly. It now requires a present measurement before formatting it. No production limit, integrity check or test assertion was disabled.
- `gofmt -l cmd internal` returned no files. `go vet ./...`, `go build ./...`, `go mod verify`, `npm.cmd run lint` and `npm.cmd run build` passed. `govulncheck ./...` and `npm.cmd audit --json` reported no findings. These are limited checks of this checkout.
- With installation-specific object settings, `GRID_TEST_WEB=true`, installed Chromium, `GRID_PERF_STAGES=true` and `GRID_BENCH=verify`, `go test -p 1 -count=1 -timeout 300s -v ./...` passed 166 top-level tests, including replay of the after matrix and four browser tests. The separately executed sizing case was skipped. The new sort probe was added afterward.
- `go test -race -p 1 -count=1 -timeout 300s -v ./...` returned failure on the controller test formatting error described above. All 18 other test-bearing packages passed. After correction, `go test -race -p 1 -count=1 -timeout 300s -v ./cmd/controller` passed, including four browser tests and replay of the original matrix. Across the two invocations, all 19 test-bearing packages and 166 top-level tests passed without race diagnostics. The opt-in sizing and sort comparisons were excluded from the race run. The test build used Windows UCRT64 GCC.

## Next gates

1. Run the [ten physical scenarios](MULTI_DEVICE_TEST_PLAN.md) on consenting Windows and Linux devices. All remain **PENDING PHYSICAL VERIFICATION**. Repeat each configuration at least three times, randomize order, record active contributors, individual calibrated rates, per-container CPU and resident memory, NIC bytes, disk activity, and queue wait distributions.
2. Use the existing 10 MB to 1 GB sharded datasets. Sweep task size independently of checkpoint frequency. Find the break-even point for CPU-intensive images and sorting versus streaming data, and measure the redo budget during failure. Retain the current default until those results support a change.
3. Before Prototype 2, compare the four policies on held-out real workloads, review tail latency under skew, measure authorization-preserving transfer optimizations, and retest signing, sandbox enforcement, recovery and backup restoration. The [roadmap](ROADMAP.md) still requires reproducible multi-host evidence. No new execution capability was added.
