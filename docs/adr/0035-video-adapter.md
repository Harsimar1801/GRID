# 0035 · Whole-file CPU video processing

Accepted for private Prototype 2 testing.

An operator submits one `grid.video.v1` task for an immutable source digest. The controller and consenting enrolled worker use matching local approvals for the source, operation, FFmpeg image and version, resource limits and deadline. The HTTP media upload accepts only the approved MP4 hash. Keep the existing private mTLS and operator authorization boundaries.

The worker verifies the bytes and stages a single input read-only. A fixed runner invokes FFprobe and CPU FFmpeg inside the prepared Linux container. It restricts the input demuxer, disables external media references, validates streams and decodes the input before running the approved operation. The runner verifies output streams and decodes outputs. It publishes a bounded receipt and byte stream after both steps succeed. The host never parses media with FFmpeg.

Progress is an advisory percentage scoped to the current open attempt. Migration 026 stores monotonic values from 1 to 99. A completed durable receipt projects 100. A new attempt starts with unknown progress. Progress never renews a lease or acts as a checkpoint.

The authenticated upload stream carries an attempt proof and a closed receipt, followed by capped chunks. Before storing bytes, the controller checks the task, current lease, owner registration, and approval. It verifies length, signature and SHA-256, writes to the derived task and digest address, then reads the object back to verify it again. PostgreSQL commits the receipt through the existing state machine and lease fence. Readers obtain the address from the committed receipt and verify the whole object before sending any bytes. Failed leases cannot make pending objects visible through the download API. A crash between the object write and the database commit can leave an unreferenced blob. The prototype uses administrator-managed media retention.

One worker processes the complete file. A retry starts from the immutable input with a new attempt. Container isolation, local worker trust and at-most-one accepted result retain the assumptions documented in ADR 0020. The user guide describes the limits and supported formats. [ADR 0020](0020-execution-consistency.md) · [Video workloads](../VIDEO_WORKLOADS.md)
