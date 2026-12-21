# Approved FFmpeg video workloads

[Runtime scheduling](RUNTIME_SCHEDULING.md) requires matching `GRID_CONTROLLER_RUNTIME_REGISTRY` and `GRID_WORKER_RUNTIME_REGISTRY` pins, fresh hardware and runtime reports, and a prepared local profile. The single-worker examples below can optionally use an approved group with `additional_workers`.

GRID defaults to one enrolled worker processing the complete file. Prototype 3 adds an opt-in distribution mode for resize and compression. The adapter is opt-in and uses CPU codecs in a prepared Linux container with a read-only root, a read-only input mount, no external network, no GPU devices, no extra capabilities and bounded scratch space. Operators select a locally approved invocation through the workload API.

| Operation | Approval JSON fields inside `operation` | Artifact |
| --- | --- | --- |
| Convert format | `{"kind":"convert","format":"mkv"}` or `{"kind":"convert","format":"webm"}` | H.264/AAC Matroska or VP9/Opus WebM |
| Convert resolution | `{"kind":"resize","width":160,"height":90}` | H.264 MP4 with the exact dimensions and square pixels |
| Compress | `{"kind":"compress","crf":34}` | H.264 MP4 with CRF 18–40 |
| Extract audio | `{"kind":"audio"}` | AAC in M4A |
| Generate thumbnail | `{"kind":"thumbnail","at_ms":1000}` | One PNG at or after the requested time |
| Extract frames | `{"kind":"frames","every_n_frames":12,"count":3}` | ZIP with consecutive PNG names in source frame order, starting at frame 0 |

Source media must be MP4 with one H.264 or MPEG-4 video track and optionally one mono or stereo AAC track. Resolution must be even, fit within 1,920 pixels per side and contain at most 2,073,600 pixels. The limits are 128 MiB per input, 10 minutes, average frame rate of at most 60 FPS, 36,000 video frames and 64 MiB per artifact. A frame request can select at most 60 frames with a stride from 1 to 600. Audio extraction requires a supported audio track. Compression uses a quality parameter, so the resulting size depends on the source.

## Distribute a resize or compression job

1. Prepare the same approved CPU FFmpeg image on each participating worker. List the permitted workers in the controller and worker approvals and set `"distributed": true` at the top level of each approval. The exact approval hashes must match. Drain and upgrade controllers and participating workers before submitting distributed media jobs.
2. Upload the approved source MP4 as below. Workload Studio shows video and audio codec metadata when the controller recognizes the sample tables. Select **Distribute video when suitable** to send the existing specification to `POST /v1/workloads/specifications?execution=auto`. The dashboard requests three attempts per task for this side-effect-free invocation.
3. Open **Partitions** to see segment and assembly progress. Open **Artifact explorer** to download the assembled MP4 after success. The application endpoint `GET /v1/jobs/{id}/application` also reports the ordered dependencies and the final verified receipt.

Automatic mode uses one task when supply, compatibility or transfer cost makes splitting unsuitable. A trial can use `?execution=parallel` to request two segments when two eligible workers and a compatible source are available. The distributed planner currently caps input at 16 MiB and requires ordinary unfragmented, constant-rate MP4 sample tables. Isolated decoding verifies the timeline again. Use `?execution=single` or leave the checkbox cleared to process the whole file with the existing limits. Small clips can complete faster on a single worker. [Distributed media decision](adr/0051-distributed-media.md)

## Prepare an image and approval

Set up the existing controller, object storage, dataset executor, enrolled worker certificate and private mTLS. Prepare the runtime under the same worker state directory the participating agent will use. The development image uses Debian FFmpeg, FFprobe and Python. Review both the image and its provenance before approving the resulting local ID. Review the deployment and runtime preparation guides. [Private setup](PHYSICAL_CLUSTER_SETUP.md) · [Runtime registry](RUNTIME_PROFILES.md)

Run these commands at the repository root on the worker host. Use an owner-private directory and legacy dataset executor settings appropriate to that installation.

```powershell
docker build -t grid-video:dev workloads/video
if ($LASTEXITCODE -ne 0) { throw "Image build failed" }
$videoImage = docker image inspect grid-video:dev --format '{{.Id}}'
if ($videoImage -cnotmatch '^sha256:[0-9a-f]{64}$') { throw "Missing approved image" }
$videoDir = Join-Path $HOME "grid-video"
New-Item -ItemType Directory -Path $videoDir -ErrorAction Stop | Out-Null
$registry = Join-Path $videoDir "runtimes.json"
@{version=1; profiles=@(@{kind="ffmpeg"; image_id=$videoImage})} |
    ConvertTo-Json -Depth 4 | Set-Content -Encoding ascii -LiteralPath $registry
$env:GRID_WORKER_RUNTIME_REGISTRY = $registry
$env:GRID_RUNTIME_CACHE_BYTES = "2147483648"
$prepared = go run ./cmd/worker runtime prepare ffmpeg --approve $videoImage | ConvertFrom-Json
if ($LASTEXITCODE -ne 0 -or $prepared.status -ne 'ready') { throw "FFmpeg preparation failed" }
$videoInput = (Resolve-Path examples/video/sample.mp4).Path
$videoHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $videoInput).Hash.ToLowerInvariant()
if (!$env:GRID_WORKER_ID) { throw "Set the enrolled worker ID first" }
$approval = Join-Path $videoDir "approval.json"
@{worker=$env:GRID_WORKER_ID; input_sha256=$videoHash; image_id=$videoImage;
  ffmpeg_version=$prepared.version; operation=@{kind="frames"; every_n_frames=12; count=3};
  cpu_percent=100; ram_mib=512; timeout_seconds=60} |
    ConvertTo-Json -Depth 4 | Set-Content -Encoding ascii -LiteralPath $approval
```

Both administrators review the same registry and invocation and install the files at their respective private local paths. Set `GRID_CONTROLLER_RUNTIME_REGISTRY` and `GRID_CONTROLLER_VIDEO_APPROVAL` on the controller and start it normally. Set `GRID_WORKER_VIDEO_APPROVAL` on the worker. Keep the existing `GRID_EXECUTION_IMAGE_ID` set to the dataset executor and the runtime registry and byte budget set to the values used for preparation. The worker contribution must cover the approval. This example uses `GRID_MEMORY_MIB=512`, `GRID_CPU_SLOTS=1`, `GRID_EXECUTION_TIMEOUT=90s` and `GRID_LEASE_SECONDS=120` on the controller. Set `GRID_PARTICIPATE=true` only with worker-owner consent.

## Upload, submit and download

For a resize reference trial, substitute the checked-in [resize configuration](../examples/video/resize.json) for the approval's operation before launch. Use the same reviewed sample MP4 and expect a 160 × 90 MP4 artifact. Download through the authenticated artifact manifest and record its checksum.

Use the operator token for the configured loopback HTTP API. For setup on separate machines, point `$videoInput` at an exact copy of the approved source on the controller machine.

```powershell
$gridApi = "http://127.0.0.1:55052"
$operatorToken = (Get-Content -Raw -LiteralPath ".grid/operator.token" -ErrorAction Stop).Trim()
$headers = @{Authorization="Bearer $operatorToken"}
$profile = Invoke-RestMethod "$gridApi/v1/runtimes" -Headers $headers |
    ForEach-Object { $_ } | Where-Object runtime -eq "grid.video.v1"
if (!$profile) { throw "Video approval is missing" }
Invoke-RestMethod "$gridApi/v1/media" -Method Post -Headers $headers -ContentType "video/mp4" -InFile $videoInput
$spec = @{
    version=1; category="video"
    runtime=@{adapter=@{name="grid.video"; version=1}; project_sha256=$profile.project_sha256}
    inputs=@(@{kind="video-sha256"; ref=$profile.input_sha256})
} | ConvertTo-Json -Depth 5
$job = Invoke-RestMethod "$gridApi/v1/workloads/specifications" -Method Post -Headers $headers -ContentType "application/json" -Body $spec
$task = @(Invoke-RestMethod "$gridApi/v1/jobs/$($job.job_id)/tasks" -Headers $headers)[0]
$task | Select-Object id,state,video_percent
```

Poll the task endpoint for `video_percent`. It starts absent, includes isolated media validation and processing, and reaches 100 after the result commits. Send `POST /v1/jobs/{job_id}/cancel` to cancel. The agent checks ownership about once a second during work and removes the container on cancellation. To change the operation, drain the existing work and update both approvals before resubmitting.

```powershell
$result = Invoke-RestMethod "$gridApi/v1/tasks/$($task.id)/result" -Headers $headers -ErrorAction Stop
if ($result.name -cnotmatch '^(video\.(mp4|mkv|webm)|audio\.m4a|thumbnail\.png|frames\.zip)$') { throw "Invalid artifact name" }
$target = Join-Path $HOME "$($task.id)-$($result.name)"
Invoke-WebRequest "$gridApi/v1/tasks/$($task.id)/artifacts/$($result.name)" -Headers $headers -OutFile $target -ErrorAction Stop
if ((Get-FileHash -Algorithm SHA256 -LiteralPath $target).Hash -ne $result.sha256) { throw "Checksum mismatch" }
```

## Reproduce the media and tests

The checked-in synthetic clip has 36 frames at 12 FPS, 320 × 180 pixels and a 440 Hz audio track. Regenerate it with `./examples/video/generate.ps1 -ImageID $videoImage`. It produced SHA-256 `e17a19e5f0880191ee7e939fbf7a587a4ad0897edf77adb06ae8b193a11e42ee` with the verified development image. Other FFmpeg or codec versions may produce different bytes.

Set `GRID_TEST_VIDEO_IMAGE` to the full prepared image ID and run `go test -count=1 -v ./internal/sandbox -run '^TestVideoDocker$'`. The controller integration also requires the disposable database and object storage setup in the README and `GRID_TEST_IMAGE_ID`.

Worker CPU is capped at 10, 50 or 100 percent of one core and memory at a power of two from 512 through 4,096 MiB. Scratch space for media and intermediate frames is capped at 80 MiB. Large frame batches may exhaust scratch before the final archive reaches its output limit. The approved deadline includes input staging, FFmpeg and output publication. The whole-file and distributed modes both report task-level progress. Segment and final artifacts use the managed artifact quota and retention. Keep the job within its retention window so assembly can retrieve completed segments. [Implementation state](PROTOTYPE_2_STATE.md) · [ADR 0035](adr/0035-video-adapter.md)
