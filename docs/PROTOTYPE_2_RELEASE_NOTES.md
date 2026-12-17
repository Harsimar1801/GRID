# GRID Prototype 2 release review

**Review candidate for private lab use.** Source review on `codex/prototype-2`. Each general-purpose category requires explicit owner consent, matching controller policy and a prepared pinned image. Participation starts disabled.

## Capability status

| Status | Capability and evidence |
| --- | --- |
| Verified locally | Prototype 1 dataset operations, managed results, session fencing and recovery. The controller and worker path ran signed CSV, Python, GCC C, Clang C++, Java, Node.js builds, FFmpeg frame extraction and NumPy/SciPy. Docker adapter tests additionally covered CMake, Maven, Gradle, Go builds, the other FFmpeg operations and all six scientific operations. |
| Verified locally | Runtime preparation and inventory, private runtime-aware placement, structured execution logs and cancellation, managed artifact checksums, Windows operator CLI, and browser workflow for dataset and scientific jobs. Other browser paths have narrower integration coverage. |
| Experimental | General-purpose execution for individually reviewed invocations. This includes small private worker groups, build-stage promotion and deterministic Monte Carlo checkpoint recovery. Evidence is local, including simulated membership and controlled local recovery. |
| Experimental | Windows desktop runtime controls and permission revocation. The native views, Go sidecar and browser tests have separate evidence. Tray behavior, clean-machine installation and upgrades require separate verification. |
| Disabled | Unrestricted code submission, online dependency installation by a job, external network access, host-directory grants, remote shells and GPU dispatch. GPU metadata is informational. |
| Pending physical verification | Prototype 1 and Prototype 2 multi-computer trials, native Linux execution and desktop, clean Windows install/upgrade, heterogeneous hardware capacity and sustained recovery. |

The [audit](PROTOTYPE_2_SECURITY_AUDIT.md) and [implementation state](PROTOTYPE_2_STATE.md) describe the exact tests and known gaps. Single-host timings and simulated comparisons do not establish LAN performance. [Benchmark evidence](BENCHMARK_RESULTS.md)

## Upgrade and verification

1. Schedule a private lab window. Drain active tasks, keep a verified backup of the PostgreSQL history and object data, and stop the controller and worker processes. Keep deployment and signing credentials private.
2. Build the controller, worker, CLI and console from the same reviewed source. Start the controller against the intended database and review migration and readiness output. Applied migrations are checksummed. Migration 030 fails queued legacy runtime retries that lack explicit replay permission. Review affected jobs before resubmission.
3. Start an enrolled dataset-only worker with an explicit contribution budget. Verify a dataset job and its result before enabling an optional runtime. Prepare the reviewed profile, then run a known sample with matching controller and owner approvals. Record the image ID and observed tool version.
4. Compare the artifact and checksum with the reference. Check cancellation, wrong-owner rejection and restart recovery through the existing tests. Use a fresh private profile for reproduction. [Local demonstration](PROTOTYPE_2_DEMO.md)
5. Rebuild any desktop installer from the audited sources. Verify its payload and dependency checks with the distribution tooling, then perform a clean install and an upgrade on a separate Windows machine. [Desktop build and installation](DESKTOP.md)

Use a restored matched backup for rollback if the updated schema is incompatible with older binaries. Fence the current controller and workers before restoring a database. [Execution and backup boundary](adr/0020-execution-consistency.md)

## Known limits

- Local approvals bind an exact invocation. Cluster-key binding, expiry and revocable distributed grants are pending.
- Linux containers share a kernel. The worker account, Docker daemon, host and reviewed image are trusted. The same operator credential covers the whole cluster.
- A desktop stop ends local participation. Global cancellation is a controller action. A lost connection can leave an attempt pending expiry.
- Each worker admits one active execution slot. Most runtime jobs are single-task and default to one attempt. Computation can repeat under explicit retry policy. The database fences accepted results. Runtime quota, dependency preparation and artifact retention apply to specific documented namespaces.
- A successful task receipt can include a nonzero program or compiler exit. Check the stage status separately. Log redaction is heuristic. Keep sensitive data out of demos and review downloaded artifacts as untrusted content.

[Security limitations](PROTOTYPE_2_SECURITY.md) · [Troubleshooting](PROTOTYPE_2_TROUBLESHOOTING.md) · [Prototype 3 roadmap](PROTOTYPE_3_ROADMAP.md)

## Release review evidence

- The local demo used a disposable schema and preloaded reviewed images. Independent Windows controller and worker processes completed the dataset smoke job with five lines across two partitions. The CLI submitted the matrix job, replayed events and verified the 162-byte report with values `[17,39]`. Its SHA-256 was `9a8efeef6416466dc55d588647441a86f1066b2702b14cccdeef5180b1367812`. The full report digest includes the invocation approval and may differ on another setup.
- All 13 packaged project examples passed the production packer and independent ZIP hash check. The demo exercises two of the submission paths. The adapter fixtures and the [independent audit](PROTOTYPE_2_SECURITY_AUDIT.md) provide broader runtime evidence.
- The Windows GNU Tauri build produced a fresh local NSIS 0.2.0 installer. Rehashing that file during Phase 49 returned SHA-256 `fc20ca3f662821746becc9f7e8de35856fe19afd8c61ed8021d08b4f245655e2`. Native smoke loaded all views with participation stopped. See the [verification record](PROTOTYPE_2_STATE.md#release-review-verification) for exact commands and packaging limits.
- [Phase 49 integration report](PROTOTYPE_2_TEST_REPORT.md) and [benchmark results](PROTOTYPE_2_BENCHMARKS.md) document the test paths, locally measured results and remaining gaps.
