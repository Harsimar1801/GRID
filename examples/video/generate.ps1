# Run from the repository root after reviewing and preparing this local image.
param([Parameter(Mandatory=$true)][string]$ImageID)
$ErrorActionPreference = 'Stop'
if ($ImageID -cnotmatch '^sha256:[0-9a-f]{64}$') { throw 'Expected an approved local image ID' }
$program = @'
import base64, subprocess
from pathlib import Path
subprocess.run(["ffmpeg", "-nostdin", "-loglevel", "error", "-f", "lavfi",
    "-i", "testsrc2=size=320x180:rate=12:duration=3", "-f", "lavfi",
    "-i", "sine=frequency=440:sample_rate=48000:duration=3",
    "-map_metadata", "-1", "-c:v", "libx264", "-threads:v", "1", "-crf", "16",
    "-c:a", "aac", "-threads:a", "1", "-b:a", "96k", "-movflags", "+faststart",
    "/tmp/sample.mp4"], check=True)
print(base64.b64encode(Path("/tmp/sample.mp4").read_bytes()).decode())
'@
$encoded = docker run --rm --pull=never --network=none --read-only --user=65532:65532 --cap-drop=ALL --security-opt=no-new-privileges --ipc=none --no-healthcheck --memory=512m --memory-swap=512m --cpus=1 --pids-limit=64 --tmpfs "/tmp:rw,noexec,nosuid,nodev,size=4m,mode=0700,uid=65532,gid=65532" --entrypoint=/usr/bin/env $ImageID -i PATH=/usr/local/bin:/usr/bin:/bin python3 -I -B -S -c $program
if ($LASTEXITCODE -ne 0 -or !$encoded) { throw 'Fixture generation failed' }
$target = Join-Path $PSScriptRoot 'sample.mp4'
[IO.File]::WriteAllBytes($target,[Convert]::FromBase64String($encoded))
Get-FileHash -Algorithm SHA256 -LiteralPath $target | Select-Object -ExpandProperty Hash
