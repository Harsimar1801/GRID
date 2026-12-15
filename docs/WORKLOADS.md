# Predefined dataset workloads

Upload a managed dataset through the authenticated operator API. Build and pin the current `grid-lines:v1` image and opt in a worker. The worker advertises its workload capability only after the image passes a structured-operation probe. The existing legacy line-counter submission path still works with either image. See [dataset ingestion](DATASETS.md) and [worker isolation](ISOLATION.md).

Submit a job with `POST /v1/datasets/{dataset_id}/jobs`. Use the optional [Idempotency-Key header](CONTROLLER_API.md#submission-keys) for retries. For example, send this JSON body to sum sales by region.

```json
{
  "operation": {"kind":"csv.group","column":"sales","group_by":["region"]},
  "max_records":500,
  "checkpoint_records":250,
  "policy":{"priority":20,"max_attempts":3,"retry_seconds":1}
}
```

The response identifies the job, partition count and aggregation mode. Queue policy is optional. `max_records` defaults to 1,000 and accepts 1–10,000, with zero selecting the default. Each partition targets 128 KiB and preserves logical records. Image tasks receive one full file. CSV datasets use the first record as the header, and columns require unique nonempty names.

Set optional `policy.min_cpu` to 10, 50 or 100 for 0.1, 0.5 or 1 CPU of available capacity. Set `policy.min_ram_mib` to 64, 128, 256, 512, 1024, 2048 or 4096. The defaults are 10 and 64. These settings filter candidates during scheduling. The sandbox still enforces the worker's configured contributions.

## Optional throughput profile

For `text.stats` or `text.lines` only, an operator who accepts retrying a full partition can request larger tasks. Send this body to the same jobs endpoint.

```json
{"operation":{"kind":"text.stats"},"checkpoint_records":0,"partition_profile":"throughput"}
```

The byte target is the dataset size divided by eight, rounded up and bounded between 128 KiB and 1 MiB. The default record cap becomes 10,000. A positive `max_records` still applies. The planner finishes each record before splitting, so the target is approximate and the partition count can differ from eight. The calculation uses immutable dataset metadata to keep retries deterministic when workers change.

This option requires an explicit zero checkpoint interval. Other operations, unknown profiles and checkpointed requests with this profile are rejected. Omitting the profile preserves the usual defaults. Larger tasks can reduce container launches but also reduce parallelism and increase the work lost after failure. See the [measured tradeoffs](PERFORMANCE_ENGINEERING_REPORT.md).

## Batch recovery

Set `checkpoint_records` to a logical record count from 1 to 10,000. Omit it for 500 or use 0 to disable intermediate saves. The response includes the effective setting. CSV headers do not count toward the interval. Quoted multiline fields stay intact. CSV, JSON Lines and text partitions larger than the interval run one sandbox per batch. Image jobs use 0 and recover one file at a time.

Each partition holds at most 64 batches, so the planner limits its record count to the smaller of `max_records` and 64 times the interval. Very small intervals can exceed the 256-partition job limit or exhaust the execution deadline. A job with any batched partition requires updated workers. See [progress inspection](CONTROLLER_API.md#batch-progress) and [replay bounds and overhead](adr/0016-batch-checkpoints.md).

## Operation configurations

| Kind | Configuration | Result |
| --- | --- | --- |
| csv.filter | `filter` with `field`, `compare` and `value` | Independent table with matching rows |
| csv.select | `fields` with column names in output order | Independent projected table |
| csv.transform | `csv_edits` with ordered `column`, `action`, optional `from` and `to` | Independent table |
| csv.aggregate | `column` | Global count, sum, minimum, maximum and mean |
| csv.group | `column` and ordered `group_by` columns | Global numeric summaries per group |
| csv.sort | `sort` with `column` and optional `numeric` and `descending` flags | Globally sorted table |
| jsonl.filter | `filter` with a top-level `field`, `compare` and `value` | Independent list of matching objects |
| jsonl.extract | `fields` with top-level names | Independent objects with selected fields |
| jsonl.transform | `json_edits` with ordered `field`, `action` and literal JSON `value` for set | Independent list of transformed objects |
| jsonl.validate | `rules` with required `field` and `type` | Global counts of records that pass or fail |
| text.words | Kind only | Global word frequencies |
| text.lines | Kind only | Global count of lines |
| text.stats | Kind only | Global line, word, rune and byte counts |
| image.resize | `image` with positive `width` and `height` up to 2,048 and optional output format | Independent nearest-neighbor resize to exact dimensions |
| image.compress | `image` with JPEG `quality` from 1–100 | Independent lossy JPEG recompression |
| image.convert | `image.format` set to `png` or `jpeg`, with optional JPEG quality | Independent converted image |
| image.grayscale | Optional `image` output format and JPEG quality | Independent grayscale image |

Comparisons are `eq`, `ne`, `contains`, `gt` and `lt`. The first three compare strings. The last two compare decimal numbers using exact rational arithmetic. For JSON filtering the JSON value must have the corresponding type. Missing fields and values of the wrong type do not match. CSV transformations support `trim`, `upper`, `lower` and literal `replace`. JSON transformations support `set` and `delete`. Extraction omits missing fields. Validation checks required top-level fields against `string`, `number`, `boolean`, `object`, `array` or `null`. Syntactically malformed JSON Lines is rejected during ingestion.

CSV numeric summaries require finite decimal values, with optional exponents. Exact numeric results are JSON strings such as `"25/2"`. Empty summaries have count zero and sum `"0"`. Sort defaults to ascending lexical order. Equal keys preserve original order across partitions. Text words are Unicode letters and digits with attached combining marks, lowercased using Unicode simple mappings. Text statistics count Unicode code points, including line delimiters. Images accept PNG and JPEG. PNG output preserves transparency and JPEG composites it over white. JPEG compression quality is an encoder setting. Output size depends on the image.

## Reading results

- `GET /v1/jobs/{job_id}/tasks` lists managed tasks in source partition order.
- `GET /v1/tasks/{task_id}/result` returns the committed partition envelope. Each envelope is checked against its stored SHA-256 receipt.
- `GET /v1/jobs/{job_id}/result` combines committed results for global operations after the job succeeds. Before then, or for independent operations, it returns 409.

Every envelope includes the operation kind, scope, data, input bytes, input and output record counts, JSON data bytes and elapsed microseconds. Global elapsed time is the sum of partition operation times. It excludes staging, Docker startup and reducer time, so it is distinct from job wall time. CSV table data includes the header and rows. Images include dimensions, format and base64 content. The legacy job summary's line total applies to legacy line-count jobs. Use the structured result for managed workloads.

Prototype limits are 256 partitions per job, 448 KiB per structured partition result including its envelope, 16 MiB for the global JSON envelope, and 16 MiB and four million pixels per input image. Output that exceeds a limit fails rather than returning a partial result. Use smaller record batches or images to fit the result limits.

## Downloading final artifacts

Use the operator bearer token with `GET /v1/jobs/{job_id}/artifact` for any succeeded managed workload. The attachment includes `Content-Length` and a lowercase hexadecimal `X-Checksum-SHA256` header over the complete file. Verify both after download. Repeating the request regenerates the same file from committed outputs, even after deleting the source dataset.

| Operations | File |
| --- | --- |
| CSV filter, select, transform, sort | UTF-8 CSV with one header, LF line endings and stable ordering |
| JSON Lines filter, extract, transform | One compact JSON object per line |
| Images | ZIP in source order with names such as `000001.png` or `000002.jpeg` |
| Summaries, groups, validation, word frequencies and text statistics | JSON containing the global data value without the metrics envelope |

Unfinished or ineligible jobs return 409. Invalid or incomplete results return 422 before any attachment bytes are sent. Downloads can exceed the global envelope limit. The controller streams partitions through private temporary files, so reserve disk space for concurrent downloads and sorted runs. CSV values are preserved verbatim as data. Import untrusted cells as text in spreadsheet software. See [ADR 0013](adr/0013-result-aggregation.md) for validation, recovery and complexity.
