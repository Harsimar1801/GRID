# 0008 · Deterministic partition manifests

Accepted 2026-12-14. Extends [dataset ingestion](0007-dataset-ingestion.md).

## Planning and storage

Partition planning is a read-only operation over one ready catalog snapshot. The operator endpoint returns a versioned JSON manifest. Each partition consists of ordered byte ranges within the managed source objects. Generating a manifest writes no objects or database rows. Repeating the same request against the same data reproduces the manifest. Clients can retain it as a JSON artifact.

The engine scans every file, checks its length and SHA-256 against PostgreSQL and rejects the entire plan on failure. The partition checksum covers all bytes in span order, including the repeated CSV header. The partition ID hashes the version, dataset ID, format, normalized options and complete partition descriptor with its ID initially empty. The descriptor includes the starting record ordinal, spans and checksum. Repeated equal records at different positions have distinct identities.

The controller derives all object keys from the trusted catalog. Consumers of generated plans use `Part.Stream` to read bounded S3 ranges and check lengths and SHA-256. Commit only after it succeeds. A client-supplied manifest is outside this trust boundary. Workers have no new storage permissions. The current endpoint computes manifests on demand and does not pin source objects against deletion. Jobs will need durable manifest references and retention before dispatch.

## Record ownership

A single forward scan assigns each logical record to exactly one partition. Partitions close at the next record boundary after reaching the byte target or record count cap. A single large record may exceed the byte target. The engine rejects plans exceeding 10,000 partitions and exposes no partial plan. Memory depends on the manifest, CSV header and parser buffers. Long text records are validated in 64 KiB fragments including UTF-8 sequences split across reads.

CSV spans use the standard parser's consumed byte offsets and preserve the original encoding, escaped quotes and line endings. Blank physical lines outside quoted fields follow Go CSV semantics. Their bytes remain in the ranges, and they contribute zero logical rows. Header-only inputs produce zero tasks. Each image is a complete validated file. File order is binary filename order, independent of database collation or upload order.

## Workload contracts

`partition.Planner` builds range manifests. A workload implementing `partition.Operation` declares accepted formats in `PlanDataset` and an aggregation mode. Independent operations can publish each output by partition ID. A global operation requires a `workload.Reducer` to combine committed outputs in the prescribed order. A retry of the same partition owns the same result slot.

The built-in line counter accepts plain text for managed planning. It produces one local count per partition. Its global reducer checks exact ID coverage, rejects duplicate IDs, negative counts and overflow, and returns zero for an empty plan. Physical line counts would miscount multiline CSV records. Existing job execution continues to use its original object-key contract.
