# 0021 · Computing console and operator read models

Accepted 2026-12-14. Extends [controller lifecycle](0004-controller-lifecycle.md) and [execution consistency](0020-execution-consistency.md).

## Controller boundary

The Next.js console is a static export. It uses hash navigation for all views and works with the existing desktop assets. The browser talks to the controller at `http://127.0.0.1:55052`. The existing unauthenticated job summary stays available. Operator views and mutations require the bearer token on each request. The console keeps the token in memory and clears it on reload or sign-out.

HTTP allows the existing local web and Tauri origins and sends an explicit preflight response. A permitted origin still requires authentication. The listener stays loopback-only. There is no server running inside the console and no new desktop privilege. Serving these assets remotely or exposing the controller HTTP listener needs a separate credential and transport review.

## Live data

Migration 017 journals worker registration, health and departure observations and batch publications. Entries contain identifiers and timestamps plus checkpoint boundary counts where applicable. Browser reads reuse the versioned operator API for submission, catalog, task status, ETA, drain and artifacts. Console projections join registry, workload and attempt metadata in PostgreSQL. The execution log shows durable lease, start, restoration and outcome transitions. Sandbox stdout and stderr stay local to workers.

A dedicated PostgreSQL connection listens for committed invalidation notifications. The bearer-protected event stream sends only a refresh hint. It closes after two minutes and on controller drain. The console coalesces hints and reconciles with periodic snapshots. Notification loss can delay a refresh. It has no effect on assignment or result ownership. The snapshot includes active workloads and the 50 most recent jobs. A direct workload link can fetch an older job. Projections bound visible history to recent records.

The topology shows logical controller connections and recovery reassignments derived from durable events. Its disconnected schematic contains no observed nodes. Capacity cards total measured headroom on idle execution workers, capped by declared limits. A missing measurement leaves the affected total unavailable. Throughput counts successful task receipts in the trailing 60 seconds.

## Admission and measurements

Managed submissions may set `policy.min_cpu` in hundredths of a CPU and `policy.min_ram_mib` in MiB. Migration 017 defaults to 10 and 64. Claims, adaptive placement and ETA consider these resource floors. They are admission requirements. Runtime CPU and memory limits remain the worker's configured contributions. Legacy clients keep their default policy and existing submit-key digests.

The benchmark view reads up to 100 completed managed jobs. A comparison requires equal dataset, normalized operation, pinned partition plan and queue policy. A single worker supplies the baseline. The distributed run must have multiple workers with started or successful attempts. Duration runs from submission to the successful job transition and includes wait time and retries. Throughput uses total pinned partition bytes divided by that duration. Recovery averages retry-to-reassignment intervals. ETA accuracy averages absolute error for timed execution estimates sampled while the job was running. Unavailable measurements stay blank. Observed speedup includes conditions such as varying worker hardware and load. Run identical jobs under controlled conditions to interpret it as a benchmark.

## Limits

Large browser downloads currently assemble a Blob in memory. The controller streams the underlying artifact. Existing dataset selection lists the first catalog page. Server logs and raw container output are inspected on their hosts. Historical connection and partition checkpoints before migration 017 have no journal backfill. Console projections and live refresh have been exercised on the local cluster. Large-fleet scaling and native Tauri runtime tests remain open.
