# GRID execution benchmarks

This guide reproduces Prototype 1 dataset benchmarks. Prototype 2 build cache and numerical benchmarks use different workloads and timing boundaries. Review their commands and evidence before comparing results. [Prototype 2 benchmark notes](BENCHMARK_RESULTS.md#prototype-2-local-evidence)

The opt-in suite in [cmd/controller](../cmd/controller/bench_suite_test.go) runs the real controller and Go worker agents on one computer. Each worker has its own approved mTLS identity, gRPC channel and local Docker sandbox. Agents run in goroutines inside the test process. They share one physical CPU, RAM, Docker daemon, network stack, PostgreSQL and object store. Agent telemetry is injected. The host CPU and memory samples in the report come from the OS. **Treat these results as local concurrent execution measurements.** They do not establish multi-device speedup or LAN performance.

See the [measured Windows results](benchmarks/windows-local-2026-12-15.md) for the first complete trial, with all seven reference checksums and the recovery measurements.

## Run locally

Use the [development setup](../README.md#run-a-local-cluster), a disposable test database, Docker with Linux containers, Compose, Go and the repository's local object settings. Build the [trusted image](ISOLATION.md#build-and-opt-in) from this checkout. The runner starts its own loopback listeners on temporary ports, creates disposable schemas and generates temporary credentials. Leave the desktop and CLI workers off. Avoid other benchmarks or heavy applications on this host during a timed run.

Run at the repository root. This PowerShell example uses the local sample PostgreSQL credentials from the README. Use the test URL appropriate to your disposable stack.

```powershell
docker compose up -d --wait
if ($LASTEXITCODE) { throw "Compose failed" }
$env:GRID_TEST_DATABASE_URL = "postgres://grid:grid-local-dev@127.0.0.1:55432/grid?sslmode=disable"
$env:GRID_TEST_CLUSTER = "true"
$env:GRID_TEST_IMAGE_ID = docker image inspect grid-lines:v1 --format '{{.Id}}'
if ($LASTEXITCODE) { throw "Build the trusted image first" }
$env:GRID_BENCH = "all"
go test -count=1 -timeout 30m -v ./cmd/controller -run '^TestGRIDBench$'
```

On Linux set the same variables with `export`. The command prints a unique directory under `.tools/benchmarks`. It publishes `report.json` and `report.md` after all selected scenarios finish successfully. Keep the entire directory, including `fixtures`, with your results. Use `-count=1` to bypass Go test caching. Set `GRID_BENCH_TRIALS` for repeated measurements. Allow a longer test timeout for larger configurations. Failed runs can leave fixture directories. A missing report is not evidence of a pass.

| Setting | Default | Meaning |
|---|---|---|
| GRID_BENCH | unset | Opt in with `all`, `matrix` or `faults`. Use `verify` for offline replay or `fixtures` to export workloads without Docker |
| GRID_BENCH_AGENTS | 4 | Highest local worker count, 1–4. Faults require at least two. The mixed case uses up to three |
| GRID_BENCH_PARTITIONS | 8 | 4–16 partitions. Four is useful for quick checks but can underfill a fast fleet |
| GRID_BENCH_TRIALS | 1 | 1–10 full repetitions. Use at least three for timing comparisons |
| GRID_BENCH_STAGGER_MS | 100 | 0–500 ms between initial clean-scenario agent launches. Zero tests synchronized polling |
| GRID_BENCH_RUN | unset | Directory name under `.tools/benchmarks` for offline verification |

Use a new terminal or clear these variables after testing. Stop the disposable stack with `docker compose down` when finished. The test deletes uploaded objects, cleans remaining objects referenced by its own schema and drops that schema. Killing the harness externally can prevent cleanup. Do not point it at a production database or bucket.

### Verify or reproduce a report

Use the directory name printed by a successful run. The verifier requires the same fixture generator, Go codecs and report schema. It does not start any services.

```powershell
$env:GRID_BENCH = "verify"
$env:GRID_BENCH_RUN = "all-REPLACE_WITH_RUN_NUMBER"
go test -count=1 -v ./cmd/controller -run '^TestGRIDBench$'
```

The verifier regenerates the inputs, requests, reference bytes and SHA-256 values. It checks the run order and contribution totals, recalculates throughput, speedup, checkpoint deltas and forecast errors, and reproduces Markdown from JSON. This checks internal consistency. It cannot prove that a report author supplied authentic timings. A new execution should reproduce results and checksums under matched dependencies. Timing varies with host load, caching and scheduling.

For local adapter, scheduler, partitioning and checkpoint costs without a cluster, run the following separately from the timed cluster suite.

```sh
go test -count=1 ./cmd/controller -run '^TestBenchmark'
go test -count=1 -run '^$' -bench '^BenchmarkSingleMachine$' -benchmem -benchtime=1s ./cmd/controller
go test -count=1 -run '^$' -bench 'Benchmark(Policies|Checkpoint|Plan|Images)$' -benchmem -benchtime=1s ./internal/scheduler ./internal/checkpoint ./internal/partition
```

The single-machine microbenchmark runs the compiled operations and local artifact writer directly on generated data with a final reference comparison. Its per-operation times exclude the cluster, storage, transport and isolation layers. Speedup uses the separately timed one-agent pipeline as the baseline so those layers are present on both sides. The policy benchmark measures just the scheduler's in-memory choice over a synthetic 128-worker fleet.

## Deterministic work

Each format has its own `fixtures/<operation>/inputs` directory, a request body in `job.json`, a reference artifact in `reference.bin` and a SHA-256 sidecar. Text also has `checkpoint.json`. The source generator uses integer formulas and a fixed record order. Non-image workloads have 512 × partitions − 3 records with an uneven final partition. Each image is one partition. The default yields 4,093 records or eight images per operation.

| Workload | Independent expected output |
|---|---|
| CSV filtering | Select generated amounts above 20. Preserve original order, quotes, header, Unicode, commas and multiline fields |
| Numeric CSV aggregation | Compute signed integer sum, count, extrema and exact rational mean over the whole source |
| Global sorting | Stable ascending numeric sort of the complete input. Repeated keys cross partitions and carry unique source IDs |
| JSON Lines transformation | Remove a field and add a Boolean. Generate compact expected objects independently |
| Text processing | Compute frequencies from a known mixture of case, punctuation, repeated words, Unicode and an unterminated final line |
| Image resizing | Evaluate the original pixel formula at every second coordinate and encode a 64 × 48 PNG |
| Image compression | Re-encode the original 128 × 96 raster at JPEG quality 68 |

The image reference uses the Go standard PNG, JPEG and ZIP codecs. Expected images are stored in source order with deterministic member names. The oracle checks the encoded artifacts, including ZIP metadata. Different codec versions can change byte-level output. The cumulative input digest covers each filename length, filename, file size and raw bytes in order. The downloaded artifact must have the declared length, match the controller's SHA-256 header and equal the independently generated reference byte for byte. Successful attempts and completed partitions must account for every input partition.

## Timing and interpretation

Each configuration and trial gets a fresh controller schema. Agents reuse their identities within that configuration so history can build across operations. Each job starts fresh agent sessions. The image probe, credential issuance, fixture generation and upload precede the timer. The scheduler uses its production completion-time and elasticity defaults. Clean leases are 60 seconds. The agent execution timeout is 45 seconds.

- **WallS** measures from the job submission request to reading the last artifact byte. It includes planning, the initial worker launch stagger, registration, queueing, input transfer, Docker startup, execution, recovery, aggregation and download. The completion poll is every 100 ms. **ExecutionS** uses the PostgreSQL job creation and completion timestamps. **ArtifactS** measures the final HTTP request and download.
- **RecordsPerS** and **MiBPerS** divide original input records or bytes by wall time, with one image counted as a record. They exclude retransmission from the numerator. **Speedup** is the same trial's one-agent wall time divided by the current time. The operation, input and result hashes must match. Missing participants suppress the comparison. **PeakActive** counts overlapping successful attempts from start acknowledgement to committed outcome. A contributing agent can still have worked sequentially.
- **ClaimMS** sums successful assignment RPC latencies measured by the agent. It includes scheduling, transactional ownership, TLS and loopback transport. Idle polls are excluded. **TransferMS** and **TransferBytes** sum recorded input streams over attempts, including retried transfers, controller reads from object storage, ownership checks and gRPC sends. Transfer timing excludes the final result download and can be missing for interrupted streams. These measures are not pure CPU scheduling cost or isolated wire latency.
- **CheckpointMS** sums successful intermediate report round trips. The final batch is excluded. **RestoreMS** sums the controller's recorded checkpoint retrieval time. **CheckpointDeltaS** compares a 256-record checkpoint interval against the same trial's unbatched text run with matching agent and contributor counts. It includes additional container launches and scheduling variance. Keep negative deltas. Component durations can overlap, so do not add them to wall time.
- **RecoveryS** measures from the database-clock injection marker to the successful replacement lease of the interrupted partition. This includes the lease wait where applicable, recovery sweep, backoff and queueing behind other work. **FaultAtS** is the local elapsed time when the fault began. A join does not require a replacement.
- **ETA** uses live estimates sampled about every 400 ms during execution. Point error is the mean absolute difference between predicted execution seconds and actual remaining database execution time. Low-confidence estimates can be ranges only. Range hits compare those total-time bounds against remaining execution plus the measured artifact request as an approximation of final aggregation. The JSON records confidence and samples. A missing estimate stays null. **HostMeanCPUPercent** and **HostPeakRAMPercent** use OS-wide observations during polling, including unrelated processes. Fault injection and initial launch can leave gaps in sampling. These values do not measure container-specific peaks.
- Repeated runs include min, median and max wall times grouped by scenario, workload, configured and contributing agents. Keep the raw observations. Tiny partitions highlight startup and control-plane overhead. A single trial cannot establish a performance trend.

The homogeneous agents advertise a simulated two-core profile and run one CPU slot with 128 MiB each. The mixed scenario assigns 128, 256 and 512 MiB ceilings, injects scheduler benchmark inputs of 600, 300 and 150 MiB/s, and delays each executor call by 0, 200 or 400 ms respectively. These constants are test inputs. No additional physical machines are implied.

## Fault scenarios

Each case runs the real checkpointed text workload with a 12-second lease, one-second retry delay and four-attempt limit. The harness waits for an acknowledged nonfinal checkpoint before acting. It never changes task rows, synthesizes committed results or shortens an outstanding lease. The first checkpoint is the trigger except for the mid-job join.

| Scenario | Injection and required evidence |
|---|---|
| shutdown | Cancel the original agent and launch another identity. After expiry the new owner must restore one batch |
| reconnect | Stop and relaunch the original identity with the same approved certificate. A fresh registration and successful restored attempt must follow |
| join | Launch another identity at the intermediate checkpoint of partition number floor(partitions / 2) in execution order. Both workers must complete work with no retries |
| network | Close just the test agent's socket and reject its own dials for 1.2 seconds. The agent reconnects over verified TLS and recovers the expired attempt |
| battery | Change mocked telemetry from 80% charging to 18% discharging with a 25% drain threshold. Wait for the controller's power restriction. Require a power-policy retry and checkpoint restore on a different worker |
| restart | Gracefully stop the controller and start a new instance on the same addresses and database. Require re-registration, expiry and restored execution |

The shutdown and restart cases are cooperative interruptions. Existing controller process-kill tests separately cover crashes at a transaction boundary. None of the battery tests require discharging a device.

## Manual multi-device validation

The private trial uses the opt-in worker listener and retains loopback operator access. Follow the [physical setup](PHYSICAL_CLUSTER_SETUP.md) and [ten-scenario plan](MULTI_DEVICE_TEST_PLAN.md). Use [benchmark results](BENCHMARK_RESULTS.md) to keep single-host and physical evidence distinct.

1. Record the source revision, Go and Docker versions, local image digests, scheduler policy, host CPU/RAM, OS, power mode and network conditions. Label the trial **physical** and record the number of distinct machines separately from the number of enrolled agents. Obtain consent on each device and use a unique worker bundle per machine.
2. Use the exported fixture sets from one local run. For just the workload files, set `GRID_BENCH=fixtures` and run `go test -count=1 -v ./cmd/controller -run '^TestGRIDBench$'` on the operator machine. Upload each inputs directory through the [dataset API](DATASETS.md) with the corresponding csv, jsonl, text or images format. Reuse those inputs, submit the exported [job bodies](WORKLOADS.md) unchanged and time submission through verified artifact download. Compare the download header and local SHA-256 against the exported reference digest.
3. Start with one physical worker. Repeat with two, three and four where available. Include a mixed-capability group. Run at least three trials per combination. Record actual successful contributors, task overlap, resource ceilings, host utilization, measured link speed, ETA history and retry events. Report cold and warm trials separately. Use only comparable one-worker trials as baselines.
4. Exercise worker stop and reconnect, adding a worker midway, a temporary loss of the dedicated test connection and a controller restart. Check the attempt history, committed checkpoints, stale result rejection and final digest. Measure actual LAN latency and link contention separately from storage-inclusive input streaming. Keep low-battery transitions simulated.
5. Retain a separate physical report with missing cases marked unavailable. Clean up the test datasets, stop participation and revoke temporary credentials. Never combine simulated and physical samples into a single speedup series.

