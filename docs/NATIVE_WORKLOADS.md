# Approved C and C++ workloads

[Runtime scheduling](RUNTIME_SCHEDULING.md) requires matching `GRID_CONTROLLER_RUNTIME_REGISTRY` and `GRID_WORKER_RUNTIME_REGISTRY` pins, fresh hardware and runtime reports, and a prepared local profile. The single-worker examples below can optionally use an approved group with `additional_workers`.

GRID runs C and C++ workloads through separate compilation and optional execution containers. GCC and Clang are both supported for either language. The controller and one named worker must independently configure the same approval. The approval covers the exact project ZIP, compiler image and version, language standard, flags, execution choice, resource limits and stage deadlines.

## Build and approve a toolchain

Use an owner-reviewed Linux Docker image containing the C and C++ drivers, their toolchain and libraries, and Python 3 for GRID's fixed stage runner. The [development image recipe](../workloads/native/Dockerfile) installs GCC and Clang inside the image. Building the recipe requires Debian package access. GRID launches stages from a locally present image without pulls or package installation. Review and pin the resulting local image ID for each profile you approve.

```powershell
docker build -t grid-native:dev workloads/native
$image = docker image inspect grid-native:dev --format '{{.Id}}'
go run ./cmd/worker runtime prepare gcc --approve $image
go run ./cmd/worker runtime prepare clang --approve $image
```

Before the preparation commands, add the desired `gcc` and `clang` entries and this image ID to the worker's local runtime registry and set a cache budget. Prepare only the profiles you intend to authorize. A program runs in the same immutable image used to compile it, so the dynamic loader and libraries match. [Runtime profile setup](RUNTIME_PROFILES.md)

## Package a project

Use [C sum](../examples/native/c-sum) for GCC and [C++ dot product](../examples/native/cpp-dot) for Clang. Compare the completed stage exit code and stdout with the [reference files](../examples/README.md).

Run `go run ./cmd/grid-project pack .\examples\native\c-sum .\c-sum.zip` and retain the printed SHA-256. The supported ZIP structure has a root `grid.json`, one or more source files, optional headers and optional declared data files.

```json
{
  "version": 1,
  "runtime": "gcc",
  "sources": ["main.c"],
  "inputs": ["numbers.txt"],
  "dependencies": []
}
```

List every translation unit. C sources use `.c` and C++ sources use `.cc`, `.cpp` or `.cxx`. Relative includes can use packaged `.h`, `.hh` and `.hpp` headers. Use a single language per build. Dependencies are supplied by the approved image. Build systems, custom linker flags, response files and compiler plugins are outside this adapter.

## Configure an invocation

Put an identical approval JSON file under the controller administrator's and worker owner's local control. Substitute the prepared version and approved digests.

```json
{
  "adapter": "grid.c.v1",
  "worker": "owner-worker-id",
  "package_sha256": "REPLACE_WITH_ZIP_SHA256",
  "compiler": "gcc",
  "image_id": "sha256:REPLACE_WITH_IMAGE_ID",
  "compiler_version": "12.2.0",
  "standard": "c17",
  "flags": ["-O2", "-Wall", "-Wextra"],
  "run": true,
  "cpu_percent": 50,
  "ram_mib": 256,
  "compile_timeout_seconds": 30,
  "run_timeout_seconds": 15
}
```

For C++ choose `grid.cpp.v1` and `c++17` or `c++20`. C also supports `c11`. The fixed flag allowlist includes `-O0`, `-O1`, `-O2`, `-Os`, `-Wall`, `-Wextra`, `-Werror` and `-pedantic`. Use at most one optimization flag. CPU limits are 10, 50 or 100 percent of one core. RAM is a power of two from 64 to 4096 MiB. Each stage can run for 1 to 300 seconds within the overall worker timeout and lease. For compile-only approval use `"run": false` and `"run_timeout_seconds": 0`.

Set `GRID_CONTROLLER_NATIVE_APPROVAL` on the controller. On the consenting, enrolled worker set `GRID_WORKER_NATIVE_APPROVAL` and `GRID_WORKER_NATIVE_BUNDLE`, the path to the reviewed ZIP. Keep the existing private mTLS and dataset-worker setup, including `GRID_EXECUTION_IMAGE_ID`. One approval can be active per worker profile. A published runtime profile alone gives no permission to build or run a project.

## Submit and retrieve results

Find the approval digest and ZIP digest via the authenticated `GET /v1/runtimes`. Submit `POST /v1/workloads/specifications` with the matching adapter. Input files come from the owner-installed ZIP.

```json
{
  "version": 1,
  "category": "c-cpp",
  "runtime": {
    "adapter": {"name": "grid.c", "version": 1},
    "project_sha256": "REPLACE_WITH_APPROVAL_DIGEST"
  },
  "inputs": [{"kind": "project-package", "ref": "REPLACE_WITH_ZIP_SHA256"}]
}
```

For C++ use `grid.cpp`. Find the task ID via `GET /v1/jobs/{job_id}/tasks`. Get compilation diagnostics, stage exit statuses and artifact checksums via `GET /v1/tasks/{task_id}/result`. Download the built ELF via `GET /v1/tasks/{task_id}/artifacts/program.elf`. Use the same route with the output filename for run artifacts. Download responses carry `X-Checksum-SHA256`. A completed task has a durable report. Inspect the stage exit statuses to distinguish compiler or program failures. A compiler failure skips execution.

| Example | Reference stdout | Reference artifact |
| --- | --- | --- |
| [Single-file GCC C sum](../examples/native/c-sum) | [8](../examples/native/c-sum.expected.txt) | `sum.txt` matches stdout |
| [Multi-file Clang C++ dot product](../examples/native/cpp-dot) | [32](../examples/native/cpp-dot.expected.txt) | `dot.txt` matches stdout |

## Isolation and limits

Both Linux stages run as a non-root UID with a read-only root filesystem, no network, no capabilities, no extra swap, and CPU, memory and PID limits. They have separate bounded temporary filesystems. Each reads the ZIP from a dedicated read-only file mount. The compiler stage extracts sources and headers. The run stage extracts declared input data and validates the compiled executable's SHA-256 before copying it to a private executable tmpfs. The worker host treats the ELF as data. The containers have no host directory, credential or Docker socket mount.

The executable cap is 128 KiB. Run artifacts are limited to eight flat regular files and 96 KiB total. Each stdout and stderr stream contributes up to 8 KiB per stage. Cancellation or a deadline triggers force-removal. The normal fenced result path is shared with the other adapters. Retries restart compilation and execution from the approved inputs. Container isolation and approved toolchains still rely on the host kernel and Docker daemon. Review source before enabling this on a private worker.
