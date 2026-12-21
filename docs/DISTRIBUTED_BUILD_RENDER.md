# Distributed builds and rendering

Use a private GRID cluster with migration 036 and matching controller and worker binaries. Start with [local setup](../README.md), [secure worker enrollment](PHYSICAL_CLUSTER_SETUP.md), and [runtime profile preparation](RUNTIME_PROFILES.md). Each worker owner must separately consent to participation, prepare the approved image in that worker's own cache, and configure the exact workload approval. The workers may use loopback, LAN or the existing [private overlay](TAILSCALE_PRIVATE_TRIAL.md).

## C and C++

1. Follow [the C/C++ setup](NATIVE_WORKLOADS.md). Use the existing [two-source C++ dot product](../examples/native/cpp-dot) as a first test and put an identical verified ZIP on each participating worker.
2. Extend the native approval with `"units": ["dot.cpp", "main.cpp"]` and `"cpu_architecture": "amd64"` for an x64 fleet. Use `arm64` only when the image, toolchain and fleet match. The sorted unit list must exactly match the package manifest sources. Add the other consenting IDs to `additional_workers`.
3. In Workload Studio select **C/C++** and the approved compiler, then select **Compile translation units across workers**. Submit the job. The equivalent API is `POST /v1/workloads/specifications?execution=parallel` with the unchanged C/C++ specification. For a regular whole build leave the option unchecked.
4. Open the job and check the per-unit stages followed by **Link**. Download `program.elf` and any approved run outputs from the final task. The dot product example prints 32. The ELF is a Linux artifact even when the Windows worker runs Docker Desktop.

Each object stays in a private local cache with up to 16 entries per compiler and a size cap per object. Changed ZIPs, image IDs, compiler versions or flags miss the cache. The build result is still fenced and verified if an object is reused. Use the existing local runtime cleanup to remove recognized cache entries.

## Blender

Build or review a Linux image with Blender and Python 3 only after the worker owner approves preparation. GRID starts from a present image pinned by its full local ID and never pulls on execution.

```powershell
docker build -t grid-blender:dev workloads/blender
$image = docker image inspect grid-blender:dev --format '{{.Id}}'
go run ./cmd/worker runtime prepare blender --approve $image
```

Register the image ID for kind `blender` on the controller and participating workers before preparation. Use the resulting detected version in the matching approval JSON on each machine. This example renders four small frames on CPU.

```json
{
  "worker": "owner-worker-id",
  "additional_workers": ["second-worker-id"],
  "image_id": "sha256:REPLACE_WITH_IMAGE_ID",
  "blender_version": "3.4.1",
  "scene": "grid-turntable.v1",
  "frames": 4,
  "frames_per_task": 2,
  "width": 48,
  "height": 48,
  "samples": 1,
  "cpu_percent": 100,
  "ram_mib": 1024,
  "timeout_seconds": 50,
  "device": "cpu"
}
```

Set the controller's `GRID_CONTROLLER_RENDER_APPROVAL` and each worker's `GRID_WORKER_RENDER_APPROVAL` to their own local copies of that JSON. Keep the existing dataset execution image and runtime cache configured. Choose **3D rendering** in Workload Studio. Select **Render frame ranges across workers** and submit. The job lists each frame range and the **Frame archive** step. Download `frames.zip` from the final task. To render on one worker leave the option unchecked.

For a reviewed custom scene replace `scene` with its SHA-256 and set `GRID_WORKER_RENDER_SCENE` on each worker to the corresponding local `.blend` file. Use baked, self-contained scenes of at most 16 MiB with no external assets or scripts. The console does not upload or approve Blender scenes. The adapter supports up to eight frames, 96 × 96 pixels and 64 samples. Individual PNGs and the final ZIP have additional byte limits.

The experimental CUDA option requires owner-approved NVIDIA Docker support, a separate approval with `"device": "cuda"` and the local `GRID_WORKER_RENDER_GPU` set to one GPU UUID. The worker qualifies the chosen device with a bounded render before offering the workload. GPU qualification and custom scenes need wider runtime verification. [Docker GPU access](https://docs.docker.com/engine/containers/gpu/)

Both workload types can retry eligible unfinished tasks after lease expiry. Small workloads may finish faster as whole jobs because each node incurs startup, scheduling and artifact validation costs. See the [local measurements](PROTOTYPE_3_STATE.md#phase-65-distributed-builds-and-rendering).
