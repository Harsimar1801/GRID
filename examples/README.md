# GRID release review examples

Run these inputs through the regular GRID submission path. Keep the reviewed source and local approval together. Use the selected image's full local ID and the version reported by runtime preparation. The [demonstration](../docs/PROTOTYPE_2_DEMO.md) gives the common setup and a complete numerical run.

| Runtime | Example | Expected evidence |
| --- | --- | --- |
| Dataset and signed CSV | [amounts.csv](data/amounts.csv), column `amount` | Count 2, sum 6, min 2, max 4, mean 3 |
| Python | [CSV analysis](python/csv-analysis) with [amounts.csv](data/amounts.csv), args `[]` | `summary.json` contains count 2 and sum 6 |
| Python | [Numerical](python/numerical) with [words.txt](data/words.txt), args `["100"]` | `result.json` contains count 100 and sum of squares 338350 |
| Python | [Matrix](python/matrix) with [matrix.jsonl](data/matrix.jsonl), args `[]` | `product.json` contains `[[17],[39]]` |
| Python | [Text](python/text) with [words.txt](data/words.txt), args `[]` | `words.json` contains `[["grid",2],["computes",2],["locally",1]]` |
| GCC C | [C sum](native/c-sum), C17 and execution enabled | [Reference stdout](native/c-sum.expected.txt) |
| Clang C++ | [C++ dot product](native/cpp-dot), C++17 and execution enabled | [Reference stdout](native/cpp-dot.expected.txt) |
| Java | [Prime count](java/prime-count), main `demo.PrimeCount` | [Reference stdout](java/prime-count.expected.txt) |
| Java | [Matrix](java/matrix), main `demo.Main` | [Reference stdout](java/matrix.expected.txt) |
| CMake | [Static library](build/cmake) | `libgrid.a`, archive with zero build exit status |
| Maven | [Java library](build/maven) | `grid.jar`, JAR with zero build exit status |
| Gradle | [Java library](build/gradle) | `grid.jar`, JAR with zero build exit status |
| Go | [Go library archive](build/go) | `grid.a`, archive with zero build exit status |
| Node.js | [Squares module](build/node) | [Expected module bytes](build/node.expected.js) |
| FFmpeg | [Sample video](video/sample.mp4) with [resize operation](video/resize.json) | `video.mp4`, 160 × 90 with verified size and hash |
| NumPy and SciPy | [Scientific operations and references](scientific/operations.json) | Numerical result matches the selected `values` array within tolerance |

Keep generated ZIPs outside the source directories. For Python upload only the indicated file, in its matching dataset format, and bind the hash of those exact bytes in the approval. For a scientific example copy only the chosen `operation` field into the approval. For FFmpeg bind the hash of the supplied MP4.

For builds, compare a cold artifact with a repeat on the same prepared image, approval and source ZIP. Toolchain changes may change the artifact bytes. Review the stage exit status and use the manifest checksum on every download. Downloaded binaries and packages are data for review.
