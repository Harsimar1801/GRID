# Windows x64 installation

Use a trusted private computer and a dedicated Windows account. Start in an isolated test environment. Before upgrading, finish jobs, stop the worker and controller, and back up the private profile and both data volumes. Start the upgraded controller before the upgraded workers so migrations through 037 can apply. Use matching v0.3.0 workers for custom graphs. To return to an earlier release, use its matching pre-upgrade backup on an isolated host.

The installers target Windows x64. Linux worker builds use the developer setup. Start with CPU execution. Budget at least one contributed CPU slot and 512 MiB per participating worker for the CSV smoke test, plus the resources needed by Windows and Docker. Optional JDK, compiler, science and rendering profiles can require more memory. Test the exact limits of each approved invocation.

## Before installation

1. Download the controller installer for the computer managing the cluster. Download the worker installer for each participating PC. One computer can run both. Obtain **SHA256SUMS.txt** from a trusted source. Both installers are unsigned.
2. In the download folder, compare the full SHA-256 values with the manifest. Windows PowerShell can calculate them with `Get-FileHash -Algorithm SHA256 .\GRID*.exe`. Stop on any mismatch. Follow Windows security policy and administrator prompts.
3. Check .NET Framework 4.8 and a modern browser on the controller. Workers need Microsoft Edge WebView2 Runtime. The worker installer can offer Microsoft's interactive bootstrapper when needed.
4. Install [Docker Desktop for Windows](https://docs.docker.com/desktop/setup/install/windows-install/) on each PC using its vendor instructions and applicable terms. Enable virtualization and the supported Linux backend. WSL 2 setup may require administrator approval and a restart. Start Docker Desktop and wait for its Linux engine. Use the local Docker context and Compose v2.
5. Allow disk space for the service images, datasets, intermediate output, worker cache and backups. The controller prepares PostgreSQL 17, Redis 7.4.7 and SeaweedFS 3.97 from versioned Docker tags. Preparation asks before downloading missing infrastructure images. The bundled processor builds locally. Optional runtime images require separate review and provisioning.

Normal operation uses the installed apps, browser and Docker. Go, Node.js, Python, Rust, a source checkout and standalone database servers are unnecessary.

## Controller

Open the controller installer, complete the per-user installation and open **GRID Controller** from Start. Use **This computer only** for the first test. To evaluate a private LAN, choose the specific trusted Ethernet or Wi-Fi IPv4 address before creating a profile. Reserve that address on your router. Avoid virtual adapters. The certificate covers the saved address.

Select **Create profile and TLS**. GRID generates a private CA, server identity, operator token and service credentials. Keep the entire profile private. If an existing profile appears unexpectedly, stop and check the Windows account before continuing.

Use **Check services**, **Prepare services**, then **Start controller**. Review both prompts. Startup applies database migrations. Check for running postgres, redis and objects services, a ready API, database and dashboard, and a successful object storage check. The first startup can take several minutes.

Choose **Open dashboard** and connect through **Settings** using **Show token** in the manager. The manager hides it after 30 seconds. The browser keeps it in memory until you disconnect or reload. Use this same window for the installed build even if the console mentions the developer token file.

For remote workers on a private tailnet, follow the [private overlay guide](PRIVATE_OVERLAY.md). Choose the network mode when creating a fresh profile.

## Worker and private LAN

Install **GRID Worker** and review its hardware and Docker checks. Leave login startup off unless you want the stopped app to open when you sign in. Approve **Prepare bundled runtime**. Wait for the image ID. The owner may decline at any stage.

In the controller issue one fresh invitation per computer with a unique ID. Send only the displayed address and the 26-character code privately to that owner. Within five minutes, choose **Find controller on Wi-Fi or Ethernet** or enter the address manually. Verify it with the operator. Use **Test connection**, then **Pair and enroll**. Finish registration within ten minutes of credential issue. Enrollment verifies TLS and then disconnects.

Review **Contribution** and choose CPU, memory, concurrent task ceiling and battery rules. The current execution path offers at most one CPU slot and one task per worker. Docker uses additional resources. **Finish with sharing off** keeps execution stopped. Choose **Allow datasets & start** when ready. Optional runtime sessions require further approvals. Stop from the window or tray before changing settings.

| Endpoint | Scope |
| --- | --- |
| TCP 55051 | Worker connection to selected controller address |
| TCP 55053 | Temporary pairing listener on the same address |
| UDP 55054 | Optional discovery on workers during invitations |
| TCP 3000 and 55052 | Local dashboard and operator API |
| TCP 55432 and 59000 | Local database and object storage |
| Docker-assigned TCP port | Redis on controller loopback |

On a trusted LAN, ask the administrator to allow only required traffic from the intended peers to the selected interface. Close temporary pairing access afterward. Use manual entry when broadcast is blocked. Leave the firewall enabled. Never forward these ports from the internet.

See [Quick start](QUICK_START.md) for the first CSV run, [troubleshooting](TROUBLESHOOTING.md) for failed checks and [backup and removal](UNINSTALL.md) before upgrading or retiring a machine.
