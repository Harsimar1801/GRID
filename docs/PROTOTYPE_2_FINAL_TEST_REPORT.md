# GRID Prototype 2 local end-to-end test report

17 December 2026 · Windows amd64, Docker Desktop Linux engine, Chromium, and the existing private GRID controller and worker on one laptop.

The tests used Workload Studio against the actual controller and enrolled `local test worker` worker. PostgreSQL, Redis and S3-compatible storage ran locally. All successful submissions used the existing operator authentication, worker mTLS, exact invocation approval, and task result verification. The controller and worker were restarted between approvals because the worker advertises one approved general-purpose invocation at a time. Workloads had one worker slot, at most 512 MiB, and no sandbox network or host filesystem access. No physical multi-laptop test was performed.

## Coverage and fixtures

Preserved the [CSV and Java evidence](PROJECT_STATE.md). Those runs used controller jobs `54096961-1c57-462b-92d0-427f9f49efbb` and `259a6672-833d-4c3f-901e-a5c07bec9435`. This pass used fresh packages from the checked-in examples. For each source or build package the actual `grid-project pack` command validated the root `grid.json`, assembled the ZIP and printed its SHA-256. Workload Studio uploaded and validated each package again. Python also received a separately uploaded benign text dataset and an isolated dependency preparation receipt.

Video and scientific workloads have different submission contracts. Video uses the checked-in sample MP4, whose SHA-256 was approved before submission. Scientific computing uses the approved typed matrix operation. Neither adapter takes a ZIP or a `grid.json`. No ZIP substitute was introduced for those adapters.

| Case | Runtime | Output check |
| --- | --- | --- |
| Python numerical | Python 3.13.18 | `result.json` agrees with the independent sum-of-squares calculation for integers 1 through 25. |
| C | GCC 12.2.0 | Compile and run exit codes, stdout and `sum.txt` compared to the source input sum. |
| C++ | Clang 14.0.6 | Compile and run exit codes, stdout and `dot.txt` compared to the independent vector dot product. |
| Node | 18.20.4 | Build exit code and exact JavaScript module bytes compared to independently generated squares. |
| CMake | 3.25.1 | Build exit code, static archive format and expected `dot` symbol. |
| Go | 1.19.8 | Build exit code, archive format and expected `Cube` symbol. |
| Maven | 3.8.7 | Build exit code and expected compiled `Grid.class` entry. |
| Gradle | 4.4.1 | Build exit code and expected compiled `Grid.class` entry. |
| FFmpeg | 5.1.9-0+deb12u1 | Three distinct source frames at the specified stride. Check the PNG dimensions and compare decoded RGB pixels with a direct local FFmpeg reference. |
| Scientific | NumPy 2.3.5 and SciPy 1.16.3 | Report and receipt matched independent matrix multiplication results `[17, 39]`. |

Build-only profiles were checked as build outputs. Downloaded binaries and JARs were inspected as files. The test did not execute them directly on the host.

All ten Studio cases passed. The durable job records were `b3465800-8554-40f2-9894-0631454b0f68` (Python), `dfdc359b-94a5-49a6-8fb1-90310a6abe6f` (C), `d8ec1a47-4713-4ef2-b76a-e1a5925ec3af` (C++), `6f20c40a-bc76-403c-adc3-f5b72a4e045d` (Node), `6a5ca14e-a249-4dc6-80a1-a65fdd20ce82` (CMake), `62b2e5dc-4cc9-4f9d-8a33-d96f9d2b8722` (Go), `fd1f9416-3963-4f23-b323-f6e83d1186a2` (Maven), `3652b6df-ddc4-4891-a27e-718df5dad9ee` (Gradle), `6b5084c7-4b67-4509-9714-1d6ecd241a01` (video) and `4daaeb53-bbb7-4a00-9ea2-46b878b0b615` (scientific).

The final verifier matched every downloaded file's bytes and SHA-256 to its authenticated manifest and download headers. Retained execution events had ordered unique sequence numbers and zero exit codes for every expected execution stage. Python stdout from the numeric run was redacted, so its generated JSON provided the correctness evidence. The separate live fixture proved stdout rendering in the browser. The video check compared all three decoded frames pixel for pixel.

## Failed checks and disposition

The initial runtime preparation command stopped on a miscopied Python digest. It was retried with the inspected full IDs and preparation passed. The initial C and C++ browser tests missed the actual form selectors and did not submit jobs. The corrected browser run submitted both and both succeeded. Early output checks used an incorrect build symbol or class path, tried to parse intentionally redacted Python stdout, and matched two distinct Python manifest entries by filename. The verified artifacts have separate IDs and types even when they share the name `result.json`. The corrected verifier distinguished those entries and compared the actual generated file. The first video verification asserted the complete list of dimensions before reading all PNG entries. The corrected pass checked the full archive and a separate decoder reference.

These failures were in the test harness or its expectations. No application defect was confirmed and no production code was changed. The recovery and security coverage is limited to the named cases. Sustained use, other operations within each adapter, and host sandbox qualification remain outside this report. After testing, the previous Java controller and worker approval were restored. The worker cache budget was increased to accommodate the already prepared profiles. The test approvals were no longer active.

## Runtime pins

The runtime registry uses full local image IDs. `docker image inspect`, `runtime prepare KIND --approve IMAGE_ID`, and `runtime status` matched on all tested profiles. The local images were reused.

| Profiles | Local image ID |
| --- | --- |
| Python | `sha256:f0fa218d5b06f9b9235024fa061cde2cb141f726de52134471053d2d9b5324a3` |
| GCC and Clang | `sha256:570ad4ad2ba2f2555854e80fb0d11fe9d05c2280be5df0e1a48ec8c453c582ab` |
| Node, CMake, Go, Maven and Gradle | `sha256:ecc9dd3e39c9bfcdf0b67186b802b40343393da87abd1ab304b0159bf08b308d` |
| FFmpeg | `sha256:b9f25ccce69bd0b70a97efd7ab37bcd8fafe2005f48b6e37a04933e4838386ee` |
| Scientific | `sha256:a208032b1dc2258ef1022577a62aa8bacdad26a911c99f69083cbf409d823f58` |

## Negative and recovery checks

| Check | Status | Evidence |
| --- | --- | --- |
| Malformed ZIP | Passed | Upload through Workload Studio received HTTP 400. The same session discarded it and successfully uploaded a valid ZIP. |
| Live stdout | Passed | The dashboard displayed the Python fixture's flushed start marker while the program was still running. |
| Running cancellation | Passed | Dashboard confirmation for `6d81d15d-9f29-456a-868a-6eb2f2f9bbc4` led to one cancelled attempt and no success. |
| Container resource limits | Passed | Inspected the running Python container after the live marker. Docker reported 0.5 CPU, 256 MiB RAM and 32 processes, no network, read-only root and no privileged mode. The dedicated Docker isolation tests also passed. |
| Timeout | Passed | The two-second approval cut short the nine-second sleep in `48074477-ed00-429a-9025-ab3a9e2e4155`. The worker and controller classified the single attempt as a timeout, and the job ended failed after its one-attempt budget. |
| Incompatible worker | Passed | Submitted `3fcdb738-fcbc-4b3b-bb75-f88d1cddb637` while the local worker lacked the exact Python invocation approval. The job had no attempts before cancellation. `TestRuntimeHardAdmission` separately checked hard admission rules. |
| Interrupted input and controller restart | Passed in isolated controller test schemas | `TestRuntimeRecoveryInterruptedInput` and `TestScientificRecoveryAcrossControllerRestart` passed under Go race detection, with a real replacement scientific runtime in the restart case. This fault injection did not run from the dashboard. |
| Physical worker separation and heterogeneous devices | Untested | The host, controller, worker, containers and browser all used the same laptop. |
| Video and scientific project ZIP upload | Not applicable | Those adapters use their native input contracts described above. |

## Reproduction and evidence

- `grid-project pack <example-directory> <output.zip>` for the eight checked-in package fixtures and the benign Python sleep fixture.
- `python .tools/p2-final-run.py python c cpp node cmake go maven gradle video scientific cancel timeout incompatible` with Chromium driving the authenticated Studio, followed by focused reruns for C and C++. `python .tools/p2-final-verify.py` verifies the saved jobs' downloaded artifacts and retained events. The local helper files and raw evidence are ignored workspace files. The artifact verifier uses manifest entry IDs and checks both the manifest and response digest.
- `go test -race -count=1 -v -timeout 8m ./cmd/controller ./internal/sandbox ./internal/scheduler -run 'Test(ScientificRecoveryAcrossControllerRestart|RuntimeRecoveryInterruptedInput|RuntimeIsolationDocker|DockerIsolation|RuntimeEligibility|WorkerCancellationAndTimeout)$'` passed the five matching controller and sandbox cases. The scheduler package had no matching test in that command. `go test -count=1 ./internal/scheduler -run TestRuntimeHardAdmission` separately passed.
- Local evidence directory is `.tools/p2-final-45a2a0fc3fd64f4f8be31aadc1ed6dfa`. It contains the package pins, runtime status, job IDs, process logs, artifact checksums and challenge outcomes. Operating credentials remain in the private controller profile.
