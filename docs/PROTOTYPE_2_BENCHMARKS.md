# GRID Prototype 2 benchmarks

**Phase 49 · 16 December 2026**

The measurements below come from one Windows 11 amd64 workstation with an Intel Core i5-12450HX (8 physical cores, 12 logical CPUs), 25,463,480,320 bytes of host RAM, Go 1.27.5, and Docker Desktop Linux engine 29.7.2 (12 visible CPUs and 12,390,772,736 bytes of memory). PostgreSQL and SeaweedFS S3 ran in local Compose containers. The measured controller cases used durable PostgreSQL claims without Redis wakeups in the test configuration. The other local services and tests could contend for resources. No physical cluster results were collected.

**Local** means invoking a worker adapter directly against its local sandbox. **Controller-mediated** means an authenticated operator submission, a real worker agent over loopback gRPC, a Docker sandbox and durable result commit on the same host. Some compatibility and fault fixtures supplied synthetic hardware or checkpoint state. The scheduling microbenchmark uses modeled workers. See the [integration report](PROTOTYPE_2_TEST_REPORT.md) for evidence by category.

## Scientific execution and scheduling

Three independent test invocations. The direct and controller-mediated runs use the same scientific image, operation and 0.5 CPU / 512 MiB approval. The matrix result is `[17,39]`. All times use observed elapsed time, except the explicitly database-timestamped intervals.

| Metric | Median | Range | Timed interval |
| --- | ---: | ---: | --- |
| Cold runtime preparation | 1,890.3 ms | 1,824.4–1,956.0 ms | First `Prepare` with a fresh GRID receipt directory and a preloaded image. Includes the isolated version probe. |
| Warm runtime preparation | 357.6 ms | 339.2–357.6 ms | Repeat `Prepare` with the valid receipt, including image and reserved-container checks. |
| Direct local sandbox | 1,334.2 ms | 1,203.4–1,350.9 ms | One `Scientific.Execute` on the prepared profile. Includes sandbox lifecycle and structured runner output. |
| Controller-mediated execution | 3,487.0 ms | 3,473.1–3,515.1 ms | Begin HTTP submission through first observed success. Started only after seeing a matching worker inventory. Includes up to one 200 ms success polling interval, queue wait, execution and commit. |
| Durable queue to lease | 1,981.3 ms | 1,960.1–1,995.4 ms | Database job creation to the successful lease timestamp. Includes the worker poll cadence and admission, placement and database work. |
| Lease to result commit | 1,371.7 ms | 1,310.3–1,484.9 ms | Database lease to successful attempt end timestamp. Includes worker staging, execution and reporting. |

For this small operation, controller-mediated turnaround was about 2.61× the direct sandbox median. A roughly two-second wait for a worker poll accounted for much of the difference in this configuration. Subsequent requests with a different polling phase, Redis wakeups or a larger calculation can have a different ratio. These runs do not establish a network latency or distributed speedup.

### In-process scheduling cost

The measured input is one deterministic runtime job and a synthetic 16-worker fleet. Each number below is a median of three Go benchmark invocations with allocation reporting. The predicted-seconds column is a model output for that fixture.

| Policy | Median CPU-side wall time per decision | Range | Predicted completion |
| --- | ---: | ---: | ---: |
| Round robin | 40.51 µs | 38.98–42.58 µs | 18.07 s |
| Least loaded | 42.58 µs | 41.43–46.11 µs | 18.07 s |
| Weighted resource-aware | 43.24 µs | 40.58–44.01 µs | 0.382 s |
| Estimated completion time | 47.04 µs | 46.13–47.40 µs | 0.382 s |

All strategies reported 4,226 bytes and 34 allocations per decision. These measurements exclude database, network, transport waits and actual worker computation.

## Transfers and restart recovery

| Metric | Samples | Median | Range | Scope |
| --- | ---: | ---: | ---: | --- |
| Project ZIP upload | 6 | 17.39 ms | 13.59–23.70 ms | Two uploads per trial, same 524,776-byte archive within each trial. Includes HTTP, validation, SHA-256 and object-store write. |
| Project ZIP download | 3 | 10.34 ms | 9.52–10.92 ms | Operator reads and verifies the full 524,776-byte ZIP. Includes the object-store read and controller verification. |
| Media publication | 3 | 128.33 ms | 105.48–144.37 ms | Durable publish stage to durable commit of a 236,987-byte frame ZIP. Includes event flushing, mTLS transfer, verification, object storage and fenced result commit. |
| Media artifact download | 3 | 8.75 ms | 7.42–9.53 ms | HTTP request to full read of the verified 236,987-byte managed artifact after manifest creation. Bytes and checksum matched the original download. |
| Restart to replacement claim | 3 | 12.145 s | 12.113–12.263 s | Stopwatch starts before stopping the controller. Ends at the replacement lease's PostgreSQL timestamp. Same-host OS and Docker VM clocks are used. |
| Restart to observed recovery | 3 | 14.114 s | 13.876–14.241 s | Same restart point to success observed over HTTP. Includes initial lease expiry, bounded retry delay, controller startup, hardware observation, checkpoint restoration and computation. |

The archive round trip measures the operator-facing package store. It does not represent automatic distribution of a ZIP to a worker. Approved worker bundles are provisioned locally. The scientific recovery fixture uses a scripted authenticated worker to commit a known prefix and a real worker to finish. The original lease is ten seconds and the restore point contains 524,288 of 1,572,865 samples. Both the restored prefix and the deterministic final answer passed in every trial.

## Build cache effectiveness

Three controller-mediated Node.js trials each ran a cold-cache build and two warm-cache submissions. All nine downloaded 27-byte artifacts matched the expected output and the same checksum. The cold median was **5,931.75 ms** (5,120.44–6,346.24 ms). The warm median was **1,992.81 ms** (1,832.26–4,074.48 ms), about **2.98×** lower turnaround by the ratio of medians. The cold timer includes first worker readiness if the worker has yet to report. A warm timer starts after confirmed cache visibility. These figures therefore include readiness and scheduling differences.

The separate local build matrix below times each adapter directly after readiness, using an empty result cache followed by a verified hit. It isolates the measured build cache effect more closely. Warm runs reuse a complete artifact and validate the local input and cached result. They do not run the build tool.

| Tool | Cold ms, median (range) | Warm ms, median (range) | Cold / warm | Bytes | SHA-256 prefix |
| --- | ---: | ---: | ---: | ---: | --- |
| CMake 3.25.1 | 1871.4 (1849.2–2145.0) | 304.6 (285.8–316.4) | 6.1× | 1236 | `b9941240e218` |
| Maven 3.8.7 | 7968.8 (7900.5–8095.1) | 282.9 (276.8–300.2) | 28.2× | 1531 | `30034f00c41a` |
| Gradle 4.4.1 | 10959.3 (10813.1–12153.0) | 303.0 (298.9–348.2) | 36.2× | 592 | `bc3b62dda53c` |
| Go 1.19.8 | 1388.4 (1232.4–1559.1) | 315.4 (306.0–329.9) | 4.4× | 2372 | `090c6ad03f82` |
| Node.js 18.20.4 | 1399.6 (1332.9–1408.0) | 287.2 (267.7–296.1) | 4.9× | 27 | `85716d6d6158` |

Each row contains three verified pairs. All six artifacts per tool matched in size and hash. The matrix does not measure incremental compilation.

## Reproduce

Use a disposable local [test environment](../README.md#verification). Set each test variable to the full locally approved ID obtained via `docker image inspect <fixture> --format '{{.Id}}'`.

| Variable | Local image reference |
| --- | --- |
| `GRID_TEST_IMAGE_ID` | `grid-lines:v1` |
| `GRID_TEST_RUNTIME_PYTHON_IMAGE` | `python:3.13-slim-bookworm` |
| `GRID_TEST_NATIVE_IMAGE` | `grid-native:dev` |
| `GRID_TEST_JAVA_IMAGE` | `grid-java:dev` |
| `GRID_TEST_BUILD_IMAGE` | `grid-build:dev` (`sha256:ecc9dd3e39c9bfcdf0b67186b802b40343393da87abd1ab304b0159bf08b308d`) |
| `GRID_TEST_VIDEO_IMAGE` | `grid-video:dev` (`sha256:b9f25ccce69bd0b70a97efd7ab37bcd8fafe2005f48b6e37a04933e4838386ee`) |
| `GRID_TEST_SCIENTIFIC_IMAGE` | `grid-scientific:dev` (`sha256:a208032b1dc2258ef1022577a62aa8bacdad26a911c99f69083cbf409d823f58`) |

On this workstation the existing disposable stack was `grid-p2-regression` and the ignored credentials file was `.tools/perf28/stack.env`. The latter is local to this workspace. Use a private Compose environment with matching `GRID_TEST_DATABASE_URL`, `GRID_TEST_CLUSTER=true` and `GRID_OBJECT_*` settings on another host.

```powershell
$env:GRID_TEST_RUNTIME_TIMINGS = "true"
go test -p 1 -count=3 -v -timeout 12m ./cmd/controller -run '^Test(ScientificWorkerEndToEnd|ScientificRecoveryAcrossControllerRestart|ProjectPackageStorage|VideoWorkerEndToEnd|BuildWorkerEndToEnd)$'
go test -p 1 -count=3 -v -timeout 8m ./internal/sandbox -run '^TestBuildDocker$'
go test -count=3 -run '^$' -bench '^BenchmarkRuntimePlacement$' -benchmem -benchtime=1s ./internal/scheduler
Remove-Item Env:GRID_TEST_RUNTIME_TIMINGS
```

The reported timings are from successful invocations. Each repetition uses fresh test state. The build adapter records a matched cold/warm pair per tool. Extra Node.js runs in the adapter test exercise invalidation and are excluded from the paired sample. The raw local runs used ignored logs under `.tools/p2-phase49-*`. Persist fixture IDs, hardware, application revisions, artifact hashes and individual timing samples when repeating.

Cold results exclude base image download, Docker startup, and OS cache flushing. Transfer timings include application verification and object I/O on loopback. Neither saturated-throughput tests nor physical network throughput were measured. The small samples characterize this setup and do not provide tail-latency estimates. Physical multi-device benchmarks remain pending for both [Prototype 1](BENCHMARK_RESULTS.md) and Prototype 2.
