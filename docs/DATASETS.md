# Dataset ingestion API

Use the controller's loopback HTTP listener and the operator bearer credential described in [local setup](LOCAL_TLS.md). Every dataset endpoint, including listing, verification and downloads, requires `Authorization: Bearer <operator-token>`. The controller enables these routes when the S3 settings are configured. It creates the configured bucket on the first upload if needed. Configure the existing `GRID_OBJECT_*` variables as described in [the README](../README.md). Set `GRID_OBJECT_TLS=true` for any non-loopback object endpoint. Keep local temporary storage private. The controller verifies each managed partition before sending it to a worker, using a temporary file above 1 MiB. See [ADR 0023](adr/0023-prototype-security.md).

| Method and path | Result |
| --- | --- |
| `POST /v1/datasets?name=weather&format=csv` | Upload and return dataset metadata with status 201 and a Location header |
| `GET /v1/datasets` | List up to 100 dataset summaries. Pass the returned `next` value as `after` to continue |
| `GET /v1/datasets/{id}` | Get metadata and the file manifest |
| `GET /v1/datasets/{id}/partitions` | Generate a verified partition manifest |
| `POST /v1/datasets/{id}/jobs` | Submit a predefined operation against pinned partitions |
| `GET /v1/datasets/{id}/files/{file}` | Stream one attachment |
| `GET /v1/datasets/{id}/files/{file}?verify=true` | Verify stored length and SHA-256 without returning file content. Return file metadata on success |
| `DELETE /v1/datasets/{id}` | Delete dataset data and metadata. Returns 204 on success |

Upload a `multipart/form-data` body using one part per file. Give each part an ordinary `Content-Disposition: form-data; name="file"; filename="example.csv"` header. Send the original bytes without a transfer encoding. The server generates dataset and file IDs and uses those IDs to build S3 keys. Display names allow letters, digits, spaces, periods, underscores, hyphens and parentheses, up to 128 characters. Path separators, consecutive periods, trailing spaces or periods, and Windows device names are rejected. Names within a collection must be unique regardless of letter case.

| Format value | Accepted inputs |
| --- | --- |
| `csv` | One UTF-8 `.csv` file with consistent field counts. Quoted multiline fields are supported |
| `jsonl` | One UTF-8 `.jsonl` file with one valid JSON value per line and no blank lines |
| `text` | One nonempty UTF-8 `.txt` file. Tabs and line breaks are allowed |
| `images` | 1–256 PNG or JPEG files. Each filename extension must match the decoded format. Each image may contain up to 8 million pixels |

The CSV parser and JSON Lines scanner bound records to about 1 MiB. `GRID_DATASET_MAX_FILE_BYTES` defaults to 64 MiB and accepts up to 1 GiB. `GRID_DATASET_QUOTA_BYTES` defaults to 2 GiB and accepts up to 1 TiB. The quota applies to all managed dataset bytes in this controller's PostgreSQL database, including reservations and pending deletions. The controller permits four concurrent uploads and bounds each transfer to 15 minutes. Uploads stage one file at a time per request in the OS temporary directory. Size that filesystem for the maximum concurrent staging volume.

The server verifies SHA-256 and size after upload before making a dataset visible. Downloads advertise Content-Length and finish only if the streamed bytes match the manifest. Treat a read error or incomplete response as failed and discard the partial file. The explicit verification endpoint returns 502 for bytes that fail the integrity check.

A delete hides the dataset before removing its objects. An active job blocks deletion. Retry the same ID if storage fails during deletion. The database retains its quota reservations until cleanup completes. The authenticated dataset list reports `reserved_bytes` for unpublished files. Automatic reconciliation handles abandoned reservations and partial multipart writes after a grace interval. See [ingestion crash recovery](adr/0024-prototype-remediation.md) and [managed workload behavior](WORKLOADS.md).

## Partitioning

Use the operator token with `GET /v1/datasets/{id}/partitions?target_bytes=8388608&max_records=50000`. Each request reads the current source files. Save the JSON response to reuse the plan.

| Query parameter | Meaning |
| --- | --- |
| `target_bytes` | Positive byte target, default 8 MiB. The engine finishes the current record when it reaches the target. Repeated CSV headers are excluded from the target |
| `max_records` | Maximum records per partition. Zero, the default, leaves only the byte target |
| `header` | CSV only. Defaults to true. Set false for headerless input so the first record counts as data |

The response contains the original file descriptors, normalized options, total record count and ordered partitions. Each partition includes a stable ID, zero-based first record, record count, byte size, SHA-256 and ordered spans. Each span identifies the file, zero-based offset and length in bytes. A CSV partition starts with the header span when enabled. To reconstruct the original CSV, keep that span once and concatenate the data spans in order. A header-only CSV has zero partitions and the original header length in `header_bytes`.

JSON Lines requires one JSON value per line. Plain text counts empty lines and an unterminated final line. Image collections group whole files sorted by filename. Each image has its own span. Increasing the byte target or record cap can resolve a 413 response when a plan would exceed 10,000 partitions. See [ADR 0008](adr/0008-partition-manifests.md) for checksums, retries and aggregation.
