# Live execution monitoring

## Watch a workload

1. Drain old agents. Upgrade the controller, workers and static console. Run the controller's normal startup migration through 028 against the same PostgreSQL database. Existing general-purpose tasks get one current-state event. Earlier output cannot be reconstructed.
2. Start an approved [runtime workload](RUNTIME_SCHEDULING.md). Open the local [console](http://127.0.0.1:3000), connect with the operator token, then select **Workloads → Workload details → Execution logs**. This view follows the job's single runtime task through retries. The newest row appears first. The attempt number changes when another execution starts.
3. Check the stage and exit code. A completed GRID task means its receipt committed. A compiler, build tool or program can still exit unsuccessfully. A cache hit has no new subprocess or replayed output. Download the task receipt for the final result and use the adapter's download route for individual artifacts.
4. To stop work, choose **Cancel workload** and confirm. The console sends `POST /v1/jobs/{job}/cancel`. PostgreSQL fences the attempt and emits the terminal state. The existing worker ownership watchdog stops local work when it detects cancellation. Container cleanup can finish later. Closing the log tab only disconnects that reader.

### What appears

| Source | Observations |
| --- | --- |
| Python | Local project and offline dependency receipt checks, stdout, stderr and process exit. Python runs unbuffered. |
| C, C++ and Java | Separate compile and run channels. Java emits dependency checks after verifying declared JAR hashes. The runner keeps JDK probe stdout private. A failed compile skips execution. |
| Offline builds | Offline manifest and image checks, tool output, build exit or cache status. Only the original job sees its logs. |
| CPU video | Runtime stages, validated progress through 98%, container exit and upload. Completion is authoritative. The stream excludes binary media, probe output and raw FFmpeg arguments. |
| Scientific computing | Stage, resource samples and container exit. Numeric inputs, result JSON and internal tracebacks stay off the stream. |
| All six adapter families | PostgreSQL task states, attempt ordinal, assigned worker on lease, classified failure and cancellation. Measured container CPU time and current RAM where available. |

Progress is stage-based unless the adapter exposes a measured percentage. The console calculates percent of one CPU from consecutive cgroup CPU times and monotonic intervals in the same attempt and stage. Measurements include the runner. Long child processes are sampled about every two seconds. Fixed numerical and video runners sample at boundaries and progress points. A missing sample means unavailable. Abrupt termination can lose the last sample or exit code. Pre-enrollment and owner-initiated dependency preparation outside any lease remain local. The task records reuse or verification of the prepared resources. No installation is triggered by monitoring.

Dataset operations and the signed CSV adapter retain their existing console journal, checkpoint and recovery views.

## API and replay

Use the existing loopback operator API. Get a task ID from `GET /v1/jobs/{job}/tasks`. Open a streaming fetch with the operator token in the authorization header. Avoid URL credentials, native EventSource without header support, browser persistence and terminal interpretation of output.

```http
GET /v1/jobs/{job}/tasks/{task}/events HTTP/1.1
Host: 127.0.0.1:55052
Authorization: Bearer <operator-token>
Accept: text/event-stream
Last-Event-ID: 0
```

Omit `Last-Event-ID` on first use or specify a nonnegative decimal sequence. A malformed cursor returns 400, a cursor ahead of the task returns 409, and an unknown or mismatched job/task pair returns 404. One stream is scoped to exactly one task. Never reuse its cursor for another task. The single operator role has cluster-wide visibility. Workers and workloads receive no read credential.

| SSE event | Meaning |
| --- | --- |
| `execution` | Persisted event with `seq`, `attempt`, database time `at` and `kind`. Values include `state`, `status`, `dependency`, `stdout`, `stderr`, `progress`, `usage`, `exit` and `failure`. |
| `gap` | Inclusive `from` and `to` range is no longer retained. Resume at the supplied ID. |
| `snapshot` | Current task state or idle keepalive. Reuses the last cursor. |
| `end` | Terminal state after retained events have drained. Stop reconnecting. |

The console reconnects after interruption with the last consumed cursor and exponential delays from 0.5 to 8 seconds. It discards duplicate rows. Each HTTP request expires after two minutes and requires fresh authentication on reconnect. PostgreSQL pages are limited to 32 records. The controller accepts 32 subscriptions at a time and checks for updates every 500 ms without holding a connection between reads. A slow subscriber has a five-second write deadline.

## Boundaries and retention

- The fixed container helper observes at most 8 KiB per output stream per stage. Lines are assembled before redaction. An incomplete line can wait until process exit. Programs that buffer output need to flush it. Ordering between stdout and stderr reflects observation order.
- Log records are limited to 1,024 bytes. Oversize or suspicious lines become `[redacted]`. Filters cover sensitive names, common assignments, bearer credentials, URLs, long opaque strings, control characters and configured Python argument values. Only runner frames are decoded. Docker diagnostics and host configuration stay local. Treat output as untrusted text. Never include secrets in code, arguments or inputs. Encoding, splitting or transforming a value can defeat text filtering. Filtering can hide benign diagnostics.
- The worker queue holds 64 samples with room reserved for stage changes. Reports contain up to eight samples with at most 1,024 batches per attempt. Flush runs at 150 ms or on a full batch. The sender retries transient RPC failures twice with the identical sequence and has a bounded final flush. Excess output can be dropped. A truncation event is best effort. Lost observations never authorize execution or change the receipt.
- PostgreSQL and the open console view each retain up to 256 events per task. API replay excludes rows older than 24 hours. A controller sweep deletes up to 4,096 expired rows each minute and at startup. Physical deletion can lag during downtime or backlog. Sequence heads survive. Close the tab to clear the in-memory view.
- Result receipts have separate retention. New local agents redact the bounded stdout and stderr fields there as well. Existing receipts are immutable. Artifact bytes are never treated as logs or rewritten. A trusted worker could fabricate its telemetry. No tenant isolation, durable worker spool or interactive shell is provided.

[Decision and security assumptions](adr/0038-execution-monitoring.md) · [Verification](PROTOTYPE_2_STATE.md#execution-monitoring-verification)
