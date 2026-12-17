# General-purpose workload artifacts

Connect to the existing loopback operator API. Use an operator bearer token in the authorization header. Get the task ID from `GET /v1/jobs/{job}/tasks`. Artifacts are available after the task reaches a terminal state.

| Request | Response |
| --- | --- |
| `GET /v1/jobs/{job}/tasks/{task}/artifacts` | Versioned manifest with job, task, attempt, expiry, artifact IDs, names, kinds, byte counts and SHA-256 digests |
| `GET /v1/jobs/{job}/tasks/{task}/artifacts/{entry}` | Verified attachment identified by the entry ID in that manifest |
| `GET /v1/tasks/{task}/artifacts/{name}` | Compatibility route for the adapter's original named files |

The manifest includes executable and JAR outputs, build packages, generated files, processed media, numerical results and a structured report. The report omits copies of separate files and log channels. It retains tool exit codes. Logs can include bounded stdout and stderr files and a snapshot of retained execution events. A failed or cancelled attempt with retained events can produce a logs-only manifest. Warm builds expose the cached artifact and their own events.

```powershell
$base = 'http://127.0.0.1:55052'
$headers = @{ Authorization = "Bearer $env:GRID_TOKEN" }
$root = "$base/v1/jobs/$job/tasks/$task/artifacts"
$manifest = Invoke-RestMethod -Uri $root -Headers $headers
$manifest.artifacts | Format-Table id,name,kind,size_bytes,sha256
$entry = $manifest.artifacts[0]
Invoke-WebRequest -Uri "$root/$($entry.id)" -Headers $headers -OutFile './grid-download'
if ((Get-FileHash -Algorithm SHA256 -LiteralPath './grid-download').Hash.ToLowerInvariant() -ne $entry.sha256) {
  throw 'Artifact checksum mismatch'
}
```

The controller sets `Content-Disposition: attachment` and `X-Checksum-SHA256`. GRID never runs a downloaded artifact. Treat files as untrusted. Read the exit code and inspect the source and artifact before using an executable. An authenticated mismatched job/task pair returns 404. Expired publications return 410. Quota rejection returns 429 on the operator API. A missing or corrupt object returns 502 before any response body containing artifact bytes is sent.

## Publication and storage

- Media workers retain the existing bounded mTLS upload. The controller verifies the approved format, length and digest, then uploads to the configured object bucket without buffering the entire payload in memory. It publishes the manifest atomically with the fenced result. Repeated or stale transfers cannot replace an accepted manifest.
- The controller creates other manifests on the first artifact request. It extracts bounded output from the checksum-verified, immutable receipt and snapshots retained events. Published manifests remain stable across retries. For logs from the live journal, request the manifest within its 24-hour window. The legacy media reader can import a pre-upgrade media result after checking its hash.
- All copies in the managed artifact namespace are fetched and hashed into a temporary file before streaming a download. This uses temporary disk space and adds one read of the full file before delivering bytes. Operator transfers share the existing two-request staging limit.
- Set `GRID_ARTIFACT_QUOTA_BYTES` on every controller sharing the same database schema. The default is 2 GiB. The quota covers both managed object bytes and outstanding staging reservations. Set `GRID_ARTIFACT_RETENTION` from `1m` to `720h`. The default is `168h`, measured from publication. Each publication supports up to 32 entries, 64 MiB per entry and 65 MiB combined. Failed media publication consumes a normal retry if quota or storage stays unavailable.
- A background sweep runs each minute and at startup. It deletes expired objects, aborts incomplete uploads and retries failed cleanup. Quota is released after successful cleanup. An unpublished reservation ages out within 30 minutes. Expired manifests keep a database tombstone so requests cannot publish the same artifact again.
- Existing task receipts, previously stored legacy media, and live event rows have separate lifecycles. Migration 029 does not remove them. The result API continues serving the original receipt for compatibility. Retention and quota apply to managed artifact objects. Previously stored legacy media needs an administrator-managed cleanup policy after upgrade.

The worker connection can publish only through its own active assignment. Workers receive neither object storage credentials nor operator artifact read access. The cluster-wide operator can read all jobs. These routes use the existing private cluster authorization model.

[Architecture decision](adr/0039-workload-artifacts.md)
