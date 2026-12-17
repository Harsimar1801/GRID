# Supported workloads and examples

Extract the outer examples ZIP once. For project uploads, keep each inner ZIP intact. Each contains a root `grid.json` with explicit source files or entry point. Compare the project SHA-256 with the examples manifest and review the source before approving execution.

## Built-in dataset operations

Choose **Create workload**. Upload one UTF-8 file for a text format or a collection of supported images. The local dataset processor comes with the worker. The default per-file cap is 64 MiB. Use small inputs for the preview.

| Format | Operations | Try this |
| --- | --- | --- |
| CSV with unique headers | Filter, select columns, transform, numeric and grouped aggregation, global sort | Filter `data/regions.csv` by `region` equals `west`. Expect IDs 1 and 3. |
| JSON Lines | Filter, extract top-level fields, transform, validate | Extract `id` from `data/regions.jsonl`. Expect IDs 1, 2 and 3 in order. |
| Plain text | Count lines or words, basic statistics | `data/words.txt` contains two lines. |
| PNG and JPEG | Resize, compress, convert or grayscale | Convert the generated `data/checker.png` to grayscale. Download the image archive. |

The controller splits supported datasets at record boundaries. It combines committed partition outputs in order and performs global aggregation where required. Small jobs may fit in one partition. Additional workers can help when there is enough independent work.

## Experimental project workloads

These require a separately provisioned, trusted local Linux runtime image. This release includes project source examples. Image preparation checks the approved local image and version. A missing image requires the administrator to supply the reviewed image first.

1. The operator opens **Runtime registry**, selects **Approve a runtime image**, and pins the independently verified local Docker image configuration ID. A mutable tag is insufficient.
2. With participation stopped, the owner opens **Runtimes**, saves a sufficient cache limit, checks requests, verifies the image ID and approves **Prepare**. Share the detected runtime version with the operator.
3. The operator opens **Workload studio**, selects a category and uploads one inner ZIP. For Python, first upload the separate dataset through **Create workload**. Select the target worker and exact runtime version. Review CPU, RAM, timeouts, entry point, inputs and package hash. Request execution approval.
4. The owner checks requests, verifies the project independently and approves or rejects this exact configuration. Approval can permit repeat runs until revoked. Choose **Start approved work** separately.
5. The operator refreshes approvals, checks the invocation and submits. Monitor logs and exit statuses, then inspect output names, sizes and hashes in the artifact explorer. Treat downloaded files as untrusted data.

| Project ZIP under `projects/` | Selection | Expected result |
| --- | --- | --- |
| python-csv-analysis.zip | Python, `main.py`, input `data/amounts.csv` | Count 2, sum 6 |
| python-matrix.zip | Python, `main.py`, input `data/matrix.jsonl` | Product `[[17],[39]]` |
| python-text.zip | Python, `main.py`, input `data/words.txt` | Two occurrences each of grid and computes, one of locally |
| native-c-sum.zip | GCC C17, run after compile | Sum 8 |
| native-cpp-dot.zip | Clang C++17, run after compile | Dot product 32 |
| java-matrix.zip | JDK, main class `demo.Main`, 256 MiB RAM, 64 MiB heap | Stdout 32 and a JAR |
| java-prime-count.zip | JDK, main class `demo.PrimeCount` | Stdout 25 |
| build-cmake.zip | CMake | Static library `libgrid.a` |
| build-go.zip | Go | Library archive `grid.a` |
| build-gradle.zip or build-maven.zip | Matching offline build profile | `grid.jar` |
| build-node.zip | Node.js | Generated squares module |

The graphical Python workflow sends an empty argument list. The included Python examples support that setting. Job containers have external networking disabled. Dependencies and build tools must already be available through the approved profile.

## Media and numerical operations

- **Video** uses a complete MP4 on one worker. Use `media/sample.mp4`, a synthetic three-second test pattern and tone. Request resize to 160 × 90. Other operations include conversion, compression, audio extraction, thumbnails and frame extraction. Inspect `media/resize.json` for the reference operation.
- **Scientific computing** supports matrix multiplication, numerical integration, statistics, linear systems, seeded Monte Carlo and numerical optimization. Use the operation values in `science/operations.json`. The multiply reference returns 17 and 39.

These two workflows take typed input directly in Studio. They do not accept project ZIPs. General-purpose programs run as individual tasks. GRID does not automatically parallelize arbitrary programs or migrate arbitrary process memory.
