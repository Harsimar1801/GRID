# 0042 · Operator console for approved workloads

Accepted for private Prototype 2 tests on 2026-12-16. Extends [the console](0021-computing-console.md), [placement](0037-runtime-placement.md), [execution monitoring](0038-execution-monitoring.md) and [artifacts](0039-workload-artifacts.md).

## Decision

The static console stays on the existing loopback operator API. Keep the bearer in tab memory and send it in request headers, including event replay and downloads. The operator still has cluster-wide access. No new listener, workspace access, runtime installation, approval mutation or interactive terminal is introduced.

Extend authenticated `GET /v1/runtimes` with an explicit subset of approved fields. The preview needs CPU hundredths, MiB and stage timeouts, Python package and input digests, the Java main class and the native run flag. Keep argument lists, owner lists, local paths and scientific operands out of this response. The immutable invocation digest covers the effective configuration. Changing a preview cannot grant extra resources or substitute a program. Validate and store uploads separately from authorizing execution.

## Operational consequences

- The registry compares controller pins with recent worker observations for ten visible workers at a time. Approval, capability and manifest reads refresh manually, on tab visibility and every 30 seconds. Ordinary execution notifications continue to refresh the active console views. A matching profile says nothing about the worker's current free capacity or permission to claim a particular lease. Show the scheduler's actual exclusions and estimated service costs when recorded.
- Runtime jobs currently have one task. Use its job-scoped stream, keep the latest 256 events in the tab and resume by sequence. ETA comes from the controller and may be unavailable. Usage and progress are observations from the current or most recent attempt. Keep the observation time visible. Missing reports stay missing.
- Only fetch artifact manifests on demand. Require matching job and task identity. A user action requests the artifact by entry ID. Check the server digest header, declared length and browser-computed SHA-256 against the manifest. The browser temporarily buffers a file up to the controller's 64 MiB per-entry limit. Download as an attachment. No document preview or automatic execution.
- A local operator can see results and diagnostics from other jobs under the same cluster credential. Do not expose the console as a public multi-tenant interface.
