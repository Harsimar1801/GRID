# Project packaging and dependency preparation

Prototype 2 stores Python, C, C++ and Java sources and input files as inert artifacts. A validated package and a ready dependency report convey no execution permission. Projects can be separately approved through the [Python](PYTHON_WORKLOADS.md), [C and C++](NATIVE_WORKLOADS.md), [Java](JAVA_WORKLOADS.md) or [software build](BUILD_WORKLOADS.md) adapter. Software builds require an exact profile descriptor and an explicit list of sources. They use offline tools and no external dependencies.

## Build a project package

Put `grid.json` at the project root. Provide a relative path to an existing Python file, list input files, and pin dependency names and versions from the approved image. Use empty arrays when the project has no inputs or dependencies.

```json
{
  "version": 1,
  "runtime": "python",
  "entry_point": "main.py",
  "inputs": ["data/sample.csv"],
  "dependencies": [{"name": "numpy", "version": "2.2.2"}]
}
```

Use lower-case dependency names with hyphens. An approved Python image for this example must already contain NumPy 2.2.2.

```powershell
go run ./cmd/grid-project pack .\my-project .\project.zip
```

Place the output outside the source directory. The CLI prints the SHA-256 of the completed ZIP. Alternatively, submit a ZIP with the contents of the project at its root. Packages allow supported source files and headers, plus CSV, TSV, JSON, JSONL, text, PNG and JPEG input files. Java packages allow declared dependency JARs with verified SHA-256 digests. The compressed ZIP limit is 16 MiB. The expanded total is 64 MiB, capped at 16 MiB per file, 32 KiB for the manifest and 512 ZIP entries. Select a directory containing just the project files. Symlinks, native executable binaries, ambiguous paths and undeclared nested archives are rejected.

## Upload and retrieve

Use the existing operator bearer token and a controller configured with object storage. The following commands assume a local HTTP controller and `$operatorToken` already set in the current session. Adjust the controller address to match your installation.

```powershell
$controller = "http://127.0.0.1:55052"
$headers = @{ Authorization = "Bearer $operatorToken" }
$receipt = Invoke-RestMethod -Method Post -Uri "$controller/v1/project-packages" -Headers $headers -ContentType "application/zip" -InFile .\project.zip
Invoke-WebRequest -Uri "$controller/v1/project-packages/$($receipt.sha256)" -Headers $headers -OutFile .\verified.zip
```

The upload reports status, manifest, digest, size and a validation log. Downloads verify the digest and ZIP before returning bytes. The address hashes exact ZIP bytes. Two different ZIP encodings of the same files can have different addresses. Packages share the operator's cluster-wide access scope. The object prefix is `project-packages/v1/`. The dataset quota does not cover that prefix. Use a disposable test bucket or an operator-defined storage and retention policy. The API does not provide package listing or deletion.

## Prepare dependencies on a worker

Follow the owner approval and preparation steps in [runtime profiles](RUNTIME_PROFILES.md). Use the same registry, image pin, cache directory and budget for both commands. Transfer the ZIP and its digest to the consenting worker through an authenticated channel. Confirm both digests before granting approval.

```powershell
go run ./cmd/worker runtime prepare python --approve $approvedImage
go run ./cmd/worker runtime dependencies .\verified.zip --approve-package $receipt.sha256 --approve-image $approvedImage
```

The second command runs a fixed metadata checker inside the prepared Python image with no network, host mounts or project files. It checks the exact installed versions without importing the declared packages. A missing, ambiguous or different version fails preparation. Dependency resolution and software installation are outside this workflow. Provision a separately reviewed offline image with the required dependencies, load it locally, and approve its new digest. Other runtime profiles remain discoverable through the inventory API.

The JSON result includes status and bounded logs. A ready report indicates a verified image with an exact matching dependency lock. GRID reuses the immutable image and keeps the most recently verified lock in the local runtime cache. Reuse requires the same prepared image, checker and normalized dependency list. Jobs cannot invoke preparation, and the controller never treats a receipt as permission to execute.
