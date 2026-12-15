# 0012 · Predefined workloads on managed datasets

Accepted 2026-12-14. Extends [partition manifests](0008-partition-manifests.md), [task delivery](0009-task-queue.md) and [worker isolation](0010-worker-isolation.md).

Managed workload jobs persist a normalized operation descriptor and ordered source range manifests. Submission takes the dataset row lock before writing the job and tasks. Deletion takes the same lock and is refused while a job is queued or running. After a terminal job, its committed results can be read even if the source is deleted.

The controller passes typed JSON data and input bytes over the authenticated queue and input stream. It verifies each partition's digest while transferring. The worker finishes staging before it launches the container, so an incomplete or corrupt stream provides no workload input. The payload receives the operation descriptor in a read-only mount at a fixed path, using the same entrypoint, filesystem, sandbox limits and network policy as the line counter. It executes only compiled adapters. Capability negotiation keeps updated workload assignments away from older clients or images.

Container output has a bounded structured envelope with operation-level metrics. PostgreSQL stores the envelope on the successful attempt under the existing parent lock and lease fence. An identical success replay returns the same acknowledgement. The legacy scalar column records a zero checkpoint marker for managed results so existing completion counters continue to work. The authenticated operator reads the partition envelope or requests a global reduction of exactly the completed task results, in manifest order.

Independent operations yield one output per partition. The controller computes global reductions on demand after successful completion. The result size cap fits the existing gRPC receive limit and keeps result bytes in PostgreSQL. Larger outputs and external sorting will need object storage and durable reduction jobs. See [the workload API and limits](../WORKLOADS.md).
