# GRID benchmark results

## Prototype 2 local evidence

Phase 49 added same-host measurements for runtime preparation, direct and controller-mediated execution, scheduling, project and artifact transfers, build cache reuse and recovery. [Prototype 2 measurements and scripts](PROTOTYPE_2_BENCHMARKS.md)

| Measurement | Evidence and interpretation |
| --- | --- |
| Offline build cache | Five profiles with three paired cold/warm runs each. Warm reads reuse a verified complete artifact. Timings include runtime checks and cache I/O. Cold runs also include actual local container builds. [Timings and command](PROTOTYPE_2_STATE.md#measured-worker-build-cache-performance) |
| Scientific calculation | Local Docker measurements cover six operations with image inspection, container lifecycle and result checks. [Command and timing boundary](SCIENTIFIC_WORKLOADS.md#reproduce-the-benchmarks) · [Recorded results](PROTOTYPE_2_STATE.md#scientific-verification) |
| Runtime scheduling | Strategy comparisons use modeled workers and synthetic preparation, transfer and execution costs. Real tests check authorization and placement separately. [Reproduce the scheduler benchmark](RUNTIME_SCHEDULING.md) |

The release demonstration is a correctness check. None of these timings measure Prototype 2 physical LAN scaling. Record hardware, tool and image versions when repeating them. The following results describe Prototype 1.

## Physical trial status

**PENDING PHYSICAL VERIFICATION.** All ten scenarios in the [multi-device test plan](MULTI_DEVICE_TEST_PLAN.md) still require distinct physical devices. This session had one Windows amd64 host. Keep the inventory, timestamps, job IDs, JSON reports, per-shard timelines, resource observations and checksums for each run. The [demo guide](DEMO_GUIDE.md) gives exact commands to collect this evidence.

| Scenario | Physical result |
| --- | --- |
| 1 · One worker | PENDING PHYSICAL VERIFICATION |
| 2 · Two workers | PENDING PHYSICAL VERIFICATION |
| 3 · Three workers | PENDING PHYSICAL VERIFICATION |
| 4 · Stop an active worker | PENDING PHYSICAL VERIFICATION |
| 5 · Add a worker during execution | PENDING PHYSICAL VERIFICATION |
| 6 · Simulated low-battery drain | PENDING PHYSICAL VERIFICATION |
| 7 · Controller restart | PENDING PHYSICAL VERIFICATION |
| 8 · Network interruption and reconnect | PENDING PHYSICAL VERIFICATION |
| 9 · Simultaneous priorities and limits | PENDING PHYSICAL VERIFICATION |
| 10 · Verified reference outputs | PENDING PHYSICAL VERIFICATION |

## Measured same-host smoke trials · 2026-12-15

Two independent native Windows worker processes shared one computer and one local Docker daemon. Transport bound to the VirtualBox host-only adapter's private IPv4 address and used verified TLS 1.3. Both workers used one CPU slot. Memory caps were 128 MiB and 256 MiB. The source was 65,536 bytes and the stable trials each completed 32 partitions. These smoke timings include HTTP planning and a one-second poll interval. One sample per case and a shared host limit the interpretation.

| Case | Contributors | Peak attempt overlap | Submission to observed success |
| --- | ---: | ---: | ---: |
| Baseline | 1 | 1 | 32.156 s |
| Two independent workers | 2 | 2 | 28.578 s |

The local comparison calculated 1.125× speedup and 0.563 parallel efficiency from these two samples. Both final artifacts, plus the drain trial artifact, matched the independent reference and SHA-256 4bf2a9beb153770476bd2e23a5941697f1e569f96771d2cd084cd49b8a944491. They reported 512 lines, 2,048 words and 65,536 runes and bytes. Evidence is under ignored .tools/lan27/baseline-verified, .tools/lan27/scale-verified and .tools/lan27/battery-verified. The battery marker caused lan-test-1 to drain and requeue its active task with reason power_policy. lan-test-2 restored five batches and completed the partition. This simulated the drain decision while collecting actual machine telemetry.

The private-IP controller was stopped and relaunched with its original profile and Compose volumes. Its cluster ID and verified artifact persisted after the input dataset had been deleted. This restart check followed completion of the smoke jobs. The broader Go suite exercises recovery during execution.

In a separate smoke check, the final Windows kit was installed, enrolled and run on the same host. It completed two 65,536-byte shards with both artifacts verified. The runner deleted both inputs. The final profile was revoked and uninstalled. Local evidence is in .tools/lan27/final-two-shards.

The first smoke run caught a runner error in the reference encoder. It omitted the final newline of GRID's JSON artifact. The final encoder compares the complete reference bytes, checksum and length. The failed trial was retained separately and its dataset was cleaned up. Recorded same-host timings should be used as setup evidence.

## Generated fixture evidence

Generation used the default 8 MiB shard ceiling and exact decimal byte sizes. The four larger local corpora were generated. The measurements above use the separate 65,536-byte corpus.

| Size | Shards | SHA-256 of ordered concatenation |
| --- | ---: | --- |
| 10,000,000 bytes | 2 | b604b7dff62d61a59815225dc228e9634ae0c70bd58468273db09f4a60f11d7d |
| 100,000,000 bytes | 12 | 72726f676ad223047711b66da3bb86a11efd2b7e8c83f87ba0625b10d69970f4 |
| 500,000,000 bytes | 60 | b02672a6d3f00c3a6489c560fb50ec24761d1fad99890b56dc43628f7b6fca77 |
| 1,000,000,000 bytes | 120 | f0e05afc3cf1f61518cd26dc64a2d26b0ca2e57bf35f882fc43c6840c07e20d7 |

The [earlier Windows benchmark](benchmarks/windows-local-2026-12-15.md) used local goroutine-based agents, injected telemetry and the real sandbox. Its coverage and timings remain separate from the independent-process smoke runs and any future physical trials.
