# Create a parallel GRID workload

Use a private GRID cluster with controller and workers upgraded through migration 037. Start with [local setup](../README.md), [runtime profiles](RUNTIME_PROFILES.md) and existing private worker enrollment. Workers opt in and individually consent to the exact image, workload and resource limits.

## Package and approve a project

GRID includes reference projects for [Python](../examples/parallel/python), [Java](../examples/parallel/java), [C](../examples/parallel/c) and [C++](../examples/parallel/cpp). Each squares 3 and 4 in independent tasks. A dependent task adds their outputs to 5 squared. The final sum is 50.

```powershell
go run ./cmd/grid-project pack .\examples\parallel\python .\parallel-python.zip
```

Keep the SHA-256 printed by the packer. Use the existing Python, Java or native runtime approval for the verified ZIP and pinned image. Copy the entire `parallel` object from `grid.json` into that approval on the controller and on each consenting worker. For Python set `input_sha256` to an empty string and `args` to an empty array. Prepare the project's existing offline dependency receipt. Java keeps the approved main class. C and C++ use `run: true`, omit the Phase 65 `units` field and keep the approved compiler and flags. Add consenting IDs to `additional_workers` and use the same verified ZIP on all of them. Uploading a ZIP only validates its packaging.

An example graph for an existing `grid.json` follows.

```json
{
  "tasks": [
    {"id":"left","parameter":3,"output":"stdout","max_attempts":2},
    {"id":"right","parameter":4,"output":"stdout","max_attempts":2},
    {"id":"combine","parameter":5,"needs":["left","right"],"output":"value.txt","max_attempts":2}
  ],
  "aggregation":"sum"
}
```

Place this object under `parallel`. List sources first and all other tasks in dependency order. List each `needs` array in manifest order without duplicates. Your program reads `GRID_TASK_ID`, `GRID_TASK_PARAMETER`, and `GRID_TASK_PARENTS`. The last variable contains a comma-separated list of committed signed integers. It is empty for source tasks. Use existing manifest `inputs` for files packaged with the workload. A node can write one signed integer to stdout, or into a declared `.txt` file under `GRID_OUTPUT`. The Python example's dependent task writes `value.txt`. The other examples use stdout. A failed program, missing declared output or invalid value cannot contribute to the aggregate.

The final node reduces terminal tasks in declaration order. Choose `collect` to keep their values in order and `sum` to produce an exact integer total. A graph of source tasks provides scatter-gather. A dependent task can consume other task values as a map-reduce stage. The graph accepts one runtime per ZIP and at most sixteen executable tasks. Each task can request one to three attempts. Completed predecessors are reused after a failure. Within an incomplete custom program, the task starts from its inputs on retry.

## Submit and inspect

In Workload Studio choose the approved language runtime. Review the package and graph preview. Submit, then use **Partitions** to see tasks waiting for dependencies, **Execution logs** to select a task, and **Artifacts** to download the final `result.json`.

The CLI accepts the same specification. Replace the hashes with the verified package SHA-256 and the invocation ID listed in authenticated `GET /v1/runtimes`. Adapt the category and adapter for the other languages.

```json
{
  "version":1,
  "category":"python",
  "runtime":{"adapter":{"name":"grid.python","version":1},"project_sha256":"APPROVAL_SHA256"},
  "inputs":[{"kind":"project-package","ref":"ZIP_SHA256"}],
  "outputs":[{"kind":"job-artifact"}],
  "retry":{"max_attempts":2,"side_effect_free":true}
}
```

```powershell
grid --profile lab workload submit spec.json --parallel --idempotency-key parallel-trial-1
grid --profile lab workload status JOB_ID --graph
grid --profile lab artifact download JOB_ID FINAL_TASK_ID result.json .\result.json
```

## Scientific computations

Use the matching [scientific approval](SCIENTIFIC_WORKLOADS.md), with a `parallel` object for one of the following cases.

| Operation | Example `parallel` | Aggregated output |
| --- | --- | --- |
| `multiply` | `{"row_blocks":2,"column_blocks":2}` | Matrix in row-major order, with each block using the entire inner dimension |
| `integrate` | `{"upper_bounds":[3,6,9]}` | One integral per upper bound, in manifest order, sharing the approved lower bound |
| `monte_carlo` | `{"replicas":2}` | Estimate and total hit count over disjoint counter ranges |

Select **Distribute numerical computations** for matrix and Monte Carlo. An approved parameter sweep always submits its task graph. The CLI uses `--parallel` with the scientific adapter, category and approval input unchanged. The CPU backend uses the existing NumPy and SciPy runtime. CUDA for matrix multiplication requires a separately approved compatible image containing CuPy, explicit `"device":"cuda"` on the approval and `GRID_WORKER_SCIENTIFIC_GPU` set to the consenting worker's GPU UUID. Workers qualify the image and device locally. CUDA still needs physical verification. [Docker GPU access](https://docs.docker.com/engine/containers/gpu/) · [CuPy memory limits](https://docs.cupy.dev/en/stable/user_guide/memory.html#limiting-gpu-memory-usage)

For the scientific API, send the same authorized specification to `POST /v1/workloads/specifications?execution=auto` to let GRID choose a whole invocation or the approved graph. This is an API option. The existing CLI and Studio controls still select explicit modes. Use explicit parallel runs to calibrate the estimate. With no comparable history the planner chooses a whole invocation for matrices and Monte Carlo. Sweeps always retain all requested bounds. Reuse the same idempotency key to retrieve the original job after a connection interruption.

Drain custom graphs before upgrading from Phase 66 and upgrade controllers and workers together. The dependency stream now carries only the declared scalar. Older project workers expect a full predecessor receipt. See [ADR 0054](adr/0054-dag-placement-and-scalar-edges.md).

The numerical input is bounded by the existing adapter. Small computations can finish sooner on a single worker. See [the Phase 66 state](PROTOTYPE_3_STATE.md#phase-66-parallel-science-and-projects) for measured timings and verification scope.
