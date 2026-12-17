# Approved Python workloads

[Runtime scheduling](RUNTIME_SCHEDULING.md) requires matching `GRID_CONTROLLER_RUNTIME_REGISTRY` and `GRID_WORKER_RUNTIME_REGISTRY` pins, fresh hardware and runtime reports, and a prepared local profile. The single-worker examples below can optionally use an approved group with `additional_workers`.

The Python adapter runs one explicitly approved invocation on one named private worker. It uses the existing authenticated controller, dataset storage, attempt lease and result receipts. A worker owner must provision a reviewed image and approve the exact invocation in local configuration.

## Package and prepare

Select a reviewed Python image with the required dependencies preinstalled, then prepare it as an approved Python profile. Use the exact version reported by preparation. See [runtime profiles](RUNTIME_PROFILES.md) and [project packaging](PROJECT_PACKAGING.md).

```powershell
go run ./cmd/grid-project pack .\examples\python\csv-analysis .\analysis.zip
$packageDigest = (Get-FileHash -Algorithm SHA256 .\analysis.zip).Hash.ToLowerInvariant()
go run ./cmd/worker runtime prepare python --approve $approvedImage
go run ./cmd/worker runtime dependencies .\analysis.zip --approve-package $packageDigest --approve-image $approvedImage
```

Upload a single nonempty dataset file to GRID as CSV, JSON Lines or text. The artifact is the exact file the worker receives, capped at 8 MiB. The worker does not need object-store credentials. Compute the SHA-256 of the exact file used in the upload. The project bundle may include additional input files described by its manifest.

Create a private local approval file on the controller and worker with identical content. Substitute the real digests, prepared version and enrolled worker ID.

```json
{
  "worker": "owner-worker-id",
  "package_sha256": "REPLACE_WITH_ZIP_SHA256",
  "image_id": "sha256:REPLACE_WITH_IMAGE_ID",
  "python_version": "3.13.18",
  "input_sha256": "REPLACE_WITH_DATASET_FILE_SHA256",
  "args": [],
  "cpu_percent": 50,
  "ram_mib": 128,
  "timeout_seconds": 30
}
```

The approved argument array goes directly to Python's script arguments. Arguments are capped at 16, with 128 bytes per argument. CPU values are 10, 50 or 100 percent of one core. RAM values are 64, 128, 256, 512, 1024, 2048 or 4096 MiB. The worker must contribute at least the approved RAM amount. The effective timeout is also bounded by the worker timeout and the remaining task lease.

On the controller set `GRID_CONTROLLER_PYTHON_APPROVAL` to the approval file path before starting. On the participating worker set `GRID_WORKER_PYTHON_APPROVAL` to its local copy and `GRID_WORKER_PYTHON_BUNDLE` to the reviewed ZIP. Use the enrolled `GRID_WORKER_ID` from the approval, the prepared runtime cache, mTLS and the existing `GRID_EXECUTION_IMAGE_ID` for dataset worker setup. Use a regular CLI worker with explicit participation. A worker profile can advertise one project approval, so select a different worker profile for the signed CSV adapter. Restart with the updated owner-controlled configuration when changing approvals.

## Submit

Request `GET /v1/runtimes` through the operator API to obtain the `project_sha256` of the approved invocation. Submit `POST /v1/workloads` with this digest and the existing dataset ID.

```json
{
  "runtime": "grid.python.v1",
  "project_sha256": "REPLACE_WITH_APPROVAL_DIGEST",
  "dataset_id": "REPLACE_WITH_DATASET_ID"
}
```

The versioned equivalent uses category `python` and adapter `grid.python` at version 1. The API cannot override resource, argument or timeout settings in the local approval. Retry and priority settings remain available. Retries restart the invocation from its original input. Python jobs have no batch checkpoints.

A program reads the dataset path from `GRID_INPUT` and writes flat regular artifact files inside `GRID_OUTPUT`. Retrieve the completed task ID from `GET /v1/jobs/{id}/tasks`. The authenticated `GET /v1/tasks/{id}/result` returns the numeric exit status and base64-encoded stdout, stderr and artifacts. Download an artifact as raw bytes with `GET /v1/tasks/{id}/artifacts/{name}`. Each log stream is capped at 8 KiB. The adapter collects at most eight artifacts and 128 KiB total. A completed GRID task indicates that the invocation returned a durable report. Check `exit_status` for the program outcome, including nonzero exits.

## Examples

| Project | Dataset file contents | Approved arguments |
| --- | --- | --- |
| Numerical | Any small nonempty file | `["100"]` |
| CSV analysis | A CSV with an `amount` column containing integers | `[]` |
| Matrix | One JSON Lines record such as `{"a":[[1,2]],"b":[[3],[4]]}` | `[]` |
| Text | UTF-8 text | `[]` |

The four projects under `examples/python` use the standard library. Pack and approve each example separately. Use the checked-in input files and compare the structured output with the references. The numerical project uses the managed dataset to exercise delivery and calculates its result from the approved argument. [Examples and expected results](../examples/README.md)

## Isolation and limits

GRID launches Python from an immutable approved image with no network, a non-root UID, no capabilities, a read-only root, bounded tmpfs and cgroup CPU, memory and PID limits. The ZIP and dataset are individual read-only mounts. Project extraction and execution happen in the container. The container has no host directory, credential or Docker socket mount. Jobs are fenced by the existing worker session, attempt and lease, and losing ownership cancels local execution. Cleanup force-removes the attempt container and reconciles its private name on a later launch.

Treat a project's code as untrusted. The owner grants permission to the exact ZIP, image, dependency environment, input bytes and invocation parameters. Containers share a kernel and require a trusted local daemon, host and reviewed image. Use the adapter on private test workers with reviewed inputs. Native Linux and physical cluster verification remain pending. [Independent audit](PROTOTYPE_2_SECURITY_AUDIT.md)
