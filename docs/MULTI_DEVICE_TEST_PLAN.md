# Multi-device test plan

**PENDING PHYSICAL VERIFICATION** applies to every scenario below. The existing [local evidence](BENCHMARK_RESULTS.md) uses one physical Windows host. Use one private controller and at least two distinct consenting workers. Record synchronized timestamps in UTC, revision, OS, CPU/RAM, configured sandbox ceilings, physical machine-to-ID mapping, network type and location, scheduler and heartbeat settings, kit checksums and image ID. Start from the [setup](PHYSICAL_CLUSTER_SETUP.md) and [demo commands](DEMO_GUIDE.md). Verify that other workloads and GRID agents are stopped on the trial devices.

## Stable throughput trials

| Scenario | Action | Required evidence |
| --- | --- | --- |
| 1 · One worker | Run scale-1a from the demo with one physical worker. Repeat with new output directories | One contributor, no retries, caps and exact outputs. Establish a baseline for each input size and settings combination |
| 2 · Two workers | Enroll a second physical device, start it, wait for telemetry, run scale-2a with the same dataset | Successful partition overlap on both unique IDs, benchmark comparison, verified artifacts |
| 3 · Three workers | Add a third physical device, run scale-3a with the same dataset | Three contributing and overlapping workers, verified artifacts, cap checks. Record the result as pending if there are only two devices |

For each tested size, repeat three times where practical. Keep cold and warm runs separate. Retain observed times, failed trials and when a group lacks true concurrency.

## Fault trials

Create a bounded checkpoint fixture and execute one trial per separate output directory. Checkpointing starts a container per batch. Begin with a 512 KB fixture and tune the run length before timing. If the workload finishes before impact is recorded, repeat with a fresh output directory and a larger bounded fixture. First verify the worker has an active attempt and a committed checkpoint. The runner records the activity and ETA twice per several seconds. Use a second operator terminal for snapshots when needed.

~~~powershell
python scripts/benchmarks/datasets.py "$base/corpora/fault" --bytes 524288
python scripts/benchmarks/run_trial.py --token-file $token run "$base/corpora/fault" "$base/fault-4a" --scenario 4 --topology physical --label stop-worker --records 512 --checkpoint 64 --poll 1
~~~

For the remaining fault scenarios, run the corresponding command and perform its action in the table below.

~~~powershell
python scripts/benchmarks/run_trial.py --token-file $token run "$base/corpora/fault" "$base/fault-5a" --scenario 5 --topology physical --label mid-job-join --records 512 --checkpoint 64 --poll 1
python scripts/benchmarks/run_trial.py --token-file $token run "$base/corpora/fault" "$base/fault-6a" --scenario 6 --topology physical --label battery-drain --records 512 --checkpoint 64 --poll 1
python scripts/benchmarks/run_trial.py --token-file $token run "$base/corpora/fault" "$base/fault-7a" --scenario 7 --topology physical --label controller-restart --records 512 --checkpoint 64 --poll 1
python scripts/benchmarks/run_trial.py --token-file $token run "$base/corpora/fault" "$base/fault-8a" --scenario 8 --topology physical --label worker-link-loss --records 512 --checkpoint 64 --poll 1
~~~

Keep one compatible survivor online when testing failures. Inspect GET /v1/jobs/{id}/tasks, the activity checkpoint and attempt arrays, the job recovery history and ETA history. The runner stores those observations with the artifact. Save separate worker and controller logs around each event.

| Scenario | Action after starting the job | Pass criteria |
| --- | --- | --- |
| 4 · Stop one worker | In the active worker's foreground terminal press Ctrl+C after its first acknowledged checkpoint. Record the time and affected task ID | Departure or offline health, authoritative lease expiration or cooperative requeue, restored batch on a healthy worker, terminal success, matching artifact and an ETA update. Account for the lease and retry delay |
| 5 · Add a worker | Start with one worker. Keep another kit ready and issue its unique bundle just before the trial. Start it with explicit consent after the first partition commits | Registration and fresh capacity/ETA samples. A new worker claims and completes pending work, with a released or stolen route recorded if observed. Keep the initial lease on its original worker |
| 6 · Simulated low battery | Launch a nominated worker with start --participate --battery-trial. When it owns an active batch, create the trial-low-battery marker in that worker profile. Leave the survivor eligible | Worker reports draining with reason power_policy while real hardware values remain intact. A batch checkpoint is published or retained. The next attempt restores it on another worker, durable progress survives and the artifact matches |
| 7 · Controller restart | After an acknowledged checkpoint, press Ctrl+C in the controller terminal. Relaunch the same start command using the original profile and endpoint. Leave Compose running | Same cluster and job IDs, durable completed partitions, safe expiry/retry, restored checkpoint for an interrupted partition if applicable, correct artifact. Record restart and recovery separately |
| 8 · Temporary network interruption | With the worker owner's consent, unplug only its dedicated test Ethernet link or disconnect its test Wi-Fi. Keep the controller and survivor connected. Wait for worker timeout and lease expiry or a replacement claim, then restore the link | Old attempt stays expired, cancelled or otherwise fenced. The worker reconnects using its approved identity. Require one successful attempt and a correct artifact. Standard workers may abandon the old attempt without replaying it, so label direct stale-report rejection as separately exercised by the fencing regression |

For scenario 6, use New-Item -ItemType File "$worker/trial-low-battery" on PowerShell or touch "$worker/trial-low-battery" on Linux. Remove that exact marker after verifying handoff to let the worker recover eligibility. The test applies the low-battery drain decision locally while the OS still measures actual battery and charging. It changes no device power setting. If an actual restriction exists, it takes precedence. On hosts without battery telemetry this trial mode can still exercise a drain. To exercise injected battery percentages and charging transitions independently, run go test -count=1 -v ./cmd/controller -run '^TestPowerTelemetryAdmissionAndYield$' with the [integration settings](../README.md#verification).

For scenario 8 record whether a stale submission was actually attempted. Use go test -count=1 -v ./cmd/controller -run '^TestFencingSessionSplitBrain$' against the disposable database for the separate stale-report test. Physical reconnection by itself verifies the durable outcome and new ownership.

## Priority, worker limits and reference work

**Scenario 9 · Concurrent priorities.** In one operator terminal run the scenario 9 command below. Once its job ID prints, immediately run the second command in another terminal. Use at least two workers, with one 128 MiB profile and one 256 MiB profile. The higher-priority job's minimum RAM makes only the larger profile eligible.

~~~powershell
python scripts/benchmarks/run_trial.py --token-file $token run "$base/corpora/fault" "$base/prio-low" --scenario 9 --topology physical --label low-priority --records 64 --priority 10 --min-ram-mib 64 --poll 1
python scripts/benchmarks/run_trial.py --token-file $token run "$base/corpora/fault" "$base/prio-high" --scenario 9 --topology physical --label high-priority --records 64 --priority 90 --min-ram-mib 256 --poll 1
~~~

Verify that both were pending during at least one assignment opportunity. Inspect job and attempt times, priority and placement decisions. Check that high-priority assignments go only to eligible workers, that those workers prefer eligible higher-priority queued work as they free up, that running work stays with its owner, and that low-priority work also progresses. Check one active slot per worker in attempt intervals. Use the worker's isolation probe and the host's Docker/container metrics to record the effective memory and CPU limits during work. Correctness requires both exact artifacts.

**Scenario 10 · Single-machine reference.** Each input shard is read by the reference implementation before upload. Require the expected input SHA-256, byte-identical reference output and a matching API checksum and length. Compare report.json reference totals across the stable and recovered trials. The physical runner measures text statistics. The Go reference suite covers CSV, JSON Lines and image workloads independently.

~~~powershell
python scripts/benchmarks/run_trial.py --token-file $token run "$base/corpora/fault" "$base/reference-10a" --scenario 10 --topology physical --label reference --records 512 --checkpoint 64 --poll 1
go test -count=1 -v ./cmd/controller -run '^TestBenchmarkReferences$'
~~~

For every scenario record pass, fail or incomplete, with measured timings and evidence paths. Leave the scenario **PENDING PHYSICAL VERIFICATION** until run on the specified number of distinct physical devices.
