# 0007 · Dataset ingestion and ownership

Accepted 2026-12-14.

The controller's authenticated operator API is the dataset ingestion boundary. It keeps the existing loopback listener and operator token. Worker certificates grant access only to worker RPCs, and the console feed exposes no dataset metadata. Local S3 access remains governed by the development environment.

PostgreSQL owns dataset metadata, SHA-256 manifests, lifecycle state and the shared quota. MinIO-compatible object storage owns file bytes. Managed keys use the `ingested/` namespace with server-generated dataset and file IDs. The current line adapter uses the separate `datasets/` namespace. This keeps deletion independent of execution state until jobs can pin a managed dataset and enforce its retention.

Each file is staged to temporary disk while its bytes are counted and hashed. The controller validates the staged file and reserves its exact size in PostgreSQL before writing it to S3. A transaction-level advisory lock serializes quota checks. The controller streams the stored object back to verify size and digest, then publishes the complete collection in a single database update. On failure it removes any reserved objects and releases quota after successful cleanup.

Object storage and PostgreSQL have separate commit boundaries. Normal failures trigger bounded cleanup, and DELETE can resume a failed deletion. A process crash can leave temporary files, staging rows, or an in-flight object write whose result is unknown. [ADR 0024](0024-prototype-remediation.md) supersedes the original manual-only cleanup policy. For manual diagnosis, inspect the `datasets` and `dataset_files` tables for abandoned non-ready records and reconcile the corresponding S3 keys after stopping writers. Operator monitoring should distinguish managed bytes from independently uploaded bucket data. Treat out-of-band writes to the managed prefix as corruption.
