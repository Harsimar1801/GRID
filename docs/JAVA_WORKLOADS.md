# Approved Java workloads

[Runtime scheduling](RUNTIME_SCHEDULING.md) requires matching `GRID_CONTROLLER_RUNTIME_REGISTRY` and `GRID_WORKER_RUNTIME_REGISTRY` pins, fresh hardware and runtime reports, and a prepared local profile. The single-worker examples below can optionally use an approved group with `additional_workers`.

GRID compiles a reviewed Java ZIP in one restricted container and runs the resulting JAR in a second. Both use the same approved JDK image. PostgreSQL records the two stage results and artifacts through the existing task lease and result receipt. A worker owner and controller administrator must approve the same invocation.

## Prepare the JDK and project

Use a reviewed Linux image with `java`, `javac`, `javap`, `jar` and Python 3 for GRID's fixed stage runner. The [development image](../workloads/java/Dockerfile) provides OpenJDK 17. It installs tools inside the image during the build. A worker runs only the immutable local image it has approved.

```powershell
docker build -t grid-java:dev workloads/java
$image = docker image inspect grid-java:dev --format '{{.Id}}'
go run ./cmd/worker runtime prepare java --approve $image
go run ./cmd/grid-project pack .\examples\java\matrix .\matrix.zip
```

Add the `java` profile and image digest to the worker's runtime registry and configure a cache budget before running preparation. Use its exact reported version when approving the project. [Runtime profile setup](RUNTIME_PROFILES.md)

Use `grid.json` at the ZIP root. List each Java source file, optional bundled input files, and any approved dependency JARs. Package names in Java source should match the qualified main class chosen in the approval.

```json
{
  "version": 1,
  "runtime": "java",
  "sources": ["demo/Main.java", "demo/Vector.java"],
  "inputs": [],
  "dependencies": [],
  "jars": []
}
```

For a dependency, put the reviewed JAR in the project and add its relative path and SHA-256 to `jars`, such as an entry with fields `path` and `sha256`. The worker checks the archive and each declared digest. The compiler uses the explicit classpath and disables annotation processors. GRID rejects manifest `Class-Path` and JAR index files that could expand that classpath. Dependency preparation uses local JARs. Maven and Gradle resolution are outside this adapter.

## Authorize and submit

Install the same private approval JSON on the controller and worker. Substitute the exact ZIP and prepared image digests, version, and enrolled worker ID.

```json
{
  "worker": "jdk-worker-id",
  "package_sha256": "REPLACE_WITH_ZIP_SHA256",
  "image_id": "sha256:REPLACE_WITH_IMAGE_ID",
  "jdk_version": "REPLACE_WITH_PREPARED_VERSION",
  "main_class": "demo.Main",
  "cpu_percent": 50,
  "ram_mib": 256,
  "heap_mib": 64,
  "compile_timeout_seconds": 25,
  "run_timeout_seconds": 15
}
```

The named class must declare `public static void main(String[])`. The compile stage requires `javac` to report the approved JDK version. CPU is 10, 50 or 100 percent of one core. Container memory is a power of two from 256 to 4096 MiB and must fit within the worker contribution. Heap starts at 32 MiB and leaves at least 128 MiB or one quarter of container RAM, whichever is larger, for JVM overhead and the stage runner. The heap cap applies to the JDK tools and the program. Both stages have configurable deadlines bounded by the worker timeout and task lease.

Set `GRID_CONTROLLER_JAVA_APPROVAL` on the controller, and `GRID_WORKER_JAVA_APPROVAL` and `GRID_WORKER_JAVA_BUNDLE` on the consenting worker. Keep the existing private mTLS and worker setup. As with C and C++, the worker uses its existing `GRID_EXECUTION_IMAGE_ID` and can advertise one local project approval at a time.

Find the approval and ZIP digests via authenticated `GET /v1/runtimes`. Submit `POST /v1/workloads/specifications` with the matching references.

```json
{
  "version": 1,
  "category": "java",
  "runtime": {
    "adapter": {"name": "grid.java", "version": 1},
    "project_sha256": "REPLACE_WITH_APPROVAL_DIGEST"
  },
  "inputs": [{"kind": "project-package", "ref": "REPLACE_WITH_ZIP_SHA256"}]
}
```

Use `GET /v1/jobs/{job_id}/tasks` to get the task ID. `GET /v1/tasks/{task_id}/result` returns both stage exit statuses, base64 stdout and stderr, and checksummed artifacts. An unsuccessful compile produces diagnostics and skips the run stage. A Java exception is recorded as a nonzero run exit with stderr. Download `program.jar` through `GET /v1/tasks/{task_id}/artifacts/program.jar`. The project JAR contains its compiled classes and a main-class manifest. Keep any approved dependency JARs alongside it for independent runs.

## Examples and limits

The example catalog pairs the prime-count and matrix archives with their qualified main classes and expected stdout. Match both the compile and run exit statuses before checking the output. [Java examples](../examples/README.md)

| Example | Main class | Reference output |
| --- | --- | --- |
| [Prime counting](../examples/java/prime-count) | `demo.PrimeCount` | [25](../examples/java/prime-count.expected.txt) |
| [Multi-file vector computation](../examples/java/matrix) | `demo.Main` | [32](../examples/java/matrix.expected.txt) in stdout and `result.txt` |

The ZIP parser bounds file sizes and counts. Java allows up to eight dependency JARs, each at most 4 MiB. The generated JAR is capped at 128 KiB. Each log stream is capped at 8 KiB per stage. The run container can return up to eight regular output files totaling at most 96 KiB. The containers run non-root with network disabled, bounded temporary storage, a read-only root and no host directory or Docker socket mounts. The run stage verifies the generated JAR digest before starting the JVM. A retry starts both stages over. See [isolation assumptions](PROTOTYPE_2_SECURITY.md).
