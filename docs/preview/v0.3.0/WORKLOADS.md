# GRID v0.3.0 example workloads

Start with the local CSV walkthrough. Install matching controller and worker versions and enable participation explicitly. The worker must prepare the bundled dataset runtime or a separately reviewed local runtime image before accepting the corresponding work. Keep the pinned image and exact workload approved on both the controller and each participating worker.

| Workload | Where to submit | Example and expected output |
| --- | --- | --- |
| CSV, JSON Lines, text and PNG/JPEG | Create workload | Filter `data/regions.csv` for region `west` and compare with `expected/regions-west.csv`. Use adaptive image batches with multiple input images. |
| CSV reduction tree | Authenticated operator API | Upload `data/tree.csv`, then submit `grid.sum.v1`. The graph sum is 36. |
| Python, Java, C/C++ and offline builds | Workload Studio | Use an inner ZIP from `projects/` and approve its exact digest. |
| C/C++ compilation graph | Workload Studio | Use an approved project with at least two independent source units and pinned compiler and flags. The final node links the executable. |
| Video | Workload Studio | Upload `media/sample.mp4` for a whole-file smoke test. A short clip may stay whole even in adaptive mode. Compatible distributed inputs use the documented MP4 restrictions. |
| Blender | Workload Studio | Use the runtime's built-in CPU turntable and choose frame ranges. |
| Scientific | Workload Studio or operator API | Start with `science/operations.json`. Approved parallel configurations cover matrix blocks, sweeps and seeded Monte Carlo. |
| Explicit Python, Java, C and C++ graphs | Workload Studio or `grid workload submit --parallel` | Use any inner `parallel-*.zip`. The aggregate equals 50. |

For a custom graph, add the `parallel` plan to `grid.json` before packaging it with `grid-project pack`. List independent sources first, then each task after all its dependencies. Choose one signed integer result per task and the fixed `sum` or `collect` reducer. Review the bounded retry policy and repeat preparation and approval when the package changes.

Open the workload detail and check each node's state, attempt count and dependencies. Get the final artifact through the authenticated dashboard or CLI. The example archive's nested checksum file covers the project ZIPs and synthetic input and reference files. The accompanying guide archive includes [custom project development](PARALLEL_WORKLOADS.md), [build and rendering setup](DISTRIBUTED_BUILD_RENDER.md), [video setup](VIDEO_WORKLOADS.md) and [scientific setup](SCIENTIFIC_WORKLOADS.md).
