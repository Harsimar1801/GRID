# Approved worker runtime profiles

For the current graphical workflow use [runtime preparation and approval](RUNTIME_APPROVALS.md). The CLI and file-based instructions below remain available for provisioned deployments.

The worker can inventory eleven approved Linux container profiles. Inventory alone grants no execution permission. See [approved offline builds](BUILD_WORKLOADS.md) for additional authorization and storage requirements.

| Kind | Version probe in the approved image |
| --- | --- |
| `python` | `python3 -I --version` |
| `gcc` | `gcc -dumpfullversion` |
| `clang` | `clang --version` |
| `java` | `java -version` with a small JVM heap |
| `cmake` | `cmake --version` |
| `maven` | `mvn -B --version` |
| `gradle` | `gradle --offline --no-daemon --version` |
| `go` | `go version` |
| `node` | `node --version` |
| `ffmpeg` | `ffmpeg -version` |
| `scientific` | NumPy and SciPy versions via fixed imports under `python3 -I`. Reprepare old NumPy-only profiles before [scientific execution](SCIENTIFIC_WORKLOADS.md) |

## Approve and prepare an image

Use Linux cgroup v2 with Docker's built-in seccomp profile. Approved images must provide `/usr/bin/env` and the required executable on `/usr/local/bin:/usr/bin:/bin:/opt/java/openjdk/bin`. GRID starts probes with an explicit environment and a read-only root filesystem. The optional [Python isolation check](PROTOTYPE_2_SECURITY.md#owner-run-benign-verification) requires a separate program digest approval after preparation.

Use a trusted Docker CLI and Linux engine on the worker. Windows workers use Docker Desktop in Linux container mode. Review the image and its provenance, then load it locally using your own Docker workflow. GRID uses the full local configuration image ID printed by `docker image inspect`. A registry manifest digest and an image tag are different identifiers. Rebuilding the image can change the ID. Choose a separate approval for each kind you intend to share.

Keep the registry file outside version control in a directory writable only by the administrator or worker owner. This PowerShell example assumes a reviewed image already tagged `reviewed-python:local`. Replace the tag with the local name selected during review.

```powershell
$approvedImage = docker image inspect reviewed-python:local --format '{{.Id}}'
if ($LASTEXITCODE -ne 0 -or $approvedImage -notmatch '^sha256:[a-f0-9]{64}$') { throw "Approved image is missing" }
$registryFile = Join-Path $HOME "grid-runtime-profiles.json"
@{
  version = 1
  profiles = @(@{kind = "python"; image_id = $approvedImage})
} | ConvertTo-Json -Depth 4 | Set-Content -Encoding ascii $registryFile
```

On the **worker**, set the registry path, state directory if customized and the maximum accounted bytes. The default limit is zero. The local command works with participation disabled. Passing `--approve` with the exact approved ID authorizes only that local preparation.

```powershell
$env:GRID_WORKER_RUNTIME_REGISTRY = $registryFile
$env:GRID_RUNTIME_CACHE_BYTES = "2147483648"
go run ./cmd/worker runtime status
go run ./cmd/worker runtime prepare python --approve $approvedImage
go run ./cmd/worker runtime status
```

Use the same settings for the participating worker process. Its ordinary enrollment and resource consent still apply. Use the same state directory for preparation, reporting and cleanup. On Linux the binary accepts the same arguments and settings. For example, run `./worker runtime prepare python --approve "$APPROVED_IMAGE"` after setting the local registry and byte budget.

On the **controller**, put the independently reviewed registry file in an administrator-controlled location and set `GRID_CONTROLLER_RUNTIME_REGISTRY` to its path before startup. A worker's reported entries must match the controller policy. A policy mismatch rejects the inventory without taking the worker out of its existing session. No REST or worker RPC can authorize preparation or mutate either local registry.

## Cache behavior and diagnostics

Review the [runtime examples](../examples/README.md) and the [release matrix](PROTOTYPE_2_RELEASE_NOTES.md#capability-status) before selecting a profile. CLI preparation, the participating agent and cleanup must use the same registry, worker state directory and byte budget. The native desktop field uses MiB. A ready profile still requires a matching invocation consented to by the worker owner.

The cache holds a private Docker tag and an owner-local receipt for each prepared profile. Repeat preparation of a valid entry reuses the receipt. Discovery checks that the tag still resolves to the exact approved Linux image and reports the detected version. Layers remain in Docker's local cache. GRID accounts for each profile's inspected image size, including reserved bytes for incomplete preparation. Shared layers can be counted more than once. The budget limits GRID's retained profiles. The owner manages whole-daemon disk usage and any images loaded outside GRID.

| Status | Meaning and action |
| --- | --- |
| `unprepared` | The exact approved image is present. Run local preparation to approve the version probe. |
| `missing_image` | Load the approved image locally, then prepare it again. |
| `docker_unavailable` | Check the local Docker CLI, Linux engine and permissions. |
| `over_budget` | Clean an unused profile or explicitly increase the worker cache budget. |
| `image_mismatch` | Verify the local image ID and policy before retrying. Images declaring anonymous volumes are rejected. |
| `preparing`, `preparation_failed` | The attempt is in progress, was interrupted, or failed. With participation stopped, check for orphaned containers. Preparation rechecks the profile's reserved names before reusing a receipt. Unconfirmed cleanup blocks readiness. |
| `invalid_cache` | Review the owner-local cache directory and restore its metadata from a trusted source. |
| `ready` | A previous isolated version probe succeeded and the cached pin matches. |

The probe uses a fixed command in a non-root, read-only container with no host mounts or network, bounded CPU, memory, process count and timeout. It retains only a validated version token. Only images the owner reviewed should be approved, since version output is produced by the image itself.

To retire a profile locally, run `go run ./cmd/worker runtime clean python`. Cleanup checks the expected pin, removes its private tag and receipt, and leaves other tags intact. Docker may release layers if the private tag was their last reference. It performs no Docker prune. A mismatched private tag requires local investigation before cleanup. After an interrupted probe, preparation or cleanup of the same profile reconciles its reserved container name.

## Runtime-aware scheduling

The worker reports the inspected Linux image architecture and, for a locally approved and ready invocation, its approval digest, local project size, dependency count and verified build-cache hint. A missing invocation digest prevents placement of that invocation even if the image is ready. Successful builds prompt a new observation. See [placement and troubleshooting](RUNTIME_SCHEDULING.md).

## Controller APIs

Use the existing operator bearer authentication for `GET /v1/runtime-profiles` and `GET /v1/workers/{id}/runtimes`. The first route lists the controller approval policy. The second shows the worker's observed profiles, byte accounting, controller observation time and freshness. The agent sends a full inventory after enrollment and every minute on its authenticated private connection. Re-registration clears the old inventory. A disconnected or revoked worker's capabilities and reports older than three minutes are withheld from the current inventory. The endpoint can still indicate when the last report arrived. See [ADR 0028](adr/0028-worker-runtime-profiles.md).
