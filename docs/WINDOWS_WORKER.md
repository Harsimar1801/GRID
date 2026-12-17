# GRID Worker for Windows · 0.2.3

Private trial build for Windows x64. **Physical multi-computer and clean-machine verification are pending.** No worker terminal is required.

## What to send

Send only `dist/windows/0.2.3/GRID Worker_0.2.3_x64-setup.exe`. See [both installers and controller setup](WINDOWS_DISTRIBUTION.md).

SHA-256 for this build is `e59b0ede6443a63f8554afade6b555bdd634b1fea5934f374c06e17897df7cc8`. The file is unsigned. Have the administrator verify the digest through a trusted channel. Respect Windows security warnings and organizational policies. Stop if the publisher or file cannot be trusted. The generated installer is excluded from Git.

The installer includes the desktop UI, Go worker, WebView2 loader and dataset processor. Workers need no source tree, PostgreSQL, Redis, MinIO, Go, Node.js or Python. Windows needs the WebView2 runtime. Its interactive bootstrapper may require internet access. Docker Desktop with local Linux x64 containers, virtualization, supported cgroups and seccomp is required to execute. Use WSL 2 or a compatible Hyper-V backend. Owner or IT approval may be needed for prerequisites. Check Docker's licensing terms for your use. No paid backend service is required.

## On the worker laptop

1. Run the installer for your account. Open **GRID Worker**. Choose **Check prerequisites** to see CPU, RAM, GPU inventory where available, WSL status and local Docker readiness. Nothing starts sharing. If needed, open the WSL Store listing and Docker installation guide, review and complete the vendor prompts, restart if requested and launch Docker Desktop. Reopen GRID to refresh PATH. Check again. WSL status alone does not qualify a Docker backend.
2. Leave **Open GRID when I sign in** off unless you want it. It opens the stopped app only. Choose **Continue** and **Prepare bundled runtime**. Wait for the image ID. This builds a local dataset image without pulling anything or modifying the legacy dataset tag.
3. Ask the operator for a fresh invitation. Select **Find controller on Wi-Fi or Ethernet**, compare the suggestion with the operator's address and choose **Use**, or type the address manually, for example `192.168.50.10:55051`. **Test connection** checks TCP before enrollment and controller TLS after enrollment. Enter the 26-character code privately and choose **Pair and enroll**. Enrollment verifies TLS, registers and disconnects. This is normal.
4. Review the limits, then choose **Finish with sharing off**. Use **Contribution** to edit CPU, memory, task ceilings, battery rules and optional GPU inventory sharing. One task and one CPU slot are currently effective maxima. Docker also consumes host resources. GPU computation stays disabled.
5. **Allow datasets & start** shares telemetry and accepts dataset work until you stop. **More options** opens the separate confirmation for [approved additional workloads](DESKTOP.md#runtime-setup). While participating the agent retries lost connections automatically. **Stop** or quit to end the session. Minimize to keep working. The tray offers Show, Pause, Stop and Quit. Use **Setup & startup** on Overview while stopped to rerun checks and change the login preference.

## On the controller only

In the installed controller, start services, enter a new worker ID and choose **Invite worker**. The following commands are for the separate source-based workflow.

Use the [private cluster guide](PHYSICAL_CLUSTER_SETUP.md#start-the-controller) for dependencies, a private profile and a matching certificate. From the repository root, use the actual private address. Stop and drain an older controller before rebuilding its binaries. Preserve its profile and original address.

```powershell
$controller = Join-Path $env:LOCALAPPDATA 'GRID-LAN\controller'
python scripts/demo/controller.py --profile $controller start --rpc 192.168.50.10:55051 --build
```

In a second private controller terminal issue one invitation per laptop. Use a new unique ID each time. Keep the terminal open while the worker pairs.

```powershell
$controller = Join-Path $env:LOCALAPPDATA 'GRID-LAN\controller'
python scripts/demo/controller.py --profile $controller invite laptop-02
```

Share the displayed address and single-use code privately. Clear the terminal and clipboard afterwards. Never share the operator token or CA key. The issuer listens for five minutes. Registration must complete within ten minutes of certificate approval. The existing manual bundle workflow remains available from **Connection**.

Only allow trusted private clients to reach controller TCP 55051 and temporary TCP 55053. Optional discovery needs UDP 55054 inbound on the worker from the controller. Do not open public access or router port forwarding. GRID changes no firewall rules. Keep the operator API local.

## Troubleshooting and removal

- No suggestion usually means the invitation expired, UDP is filtered, or Wi-Fi client isolation is enabled. Type the address manually. Check both TCP ports and the certificate address. A loopback address reaches only the current computer.
- If pairing fails, compare the address and clock. Request a fresh invitation after expiry. If a bundle already arrived, choose **Retry enrollment**. An interrupted approval may require revocation before reissuing. Protect the private folder under `%LOCALAPPDATA%\local.grid.worker`. Do not overwrite or share another worker's bundle.
- If preparation fails, check Docker Desktop is running in Linux mode, BuildKit is available, and disk space is sufficient. Check **Activity** after start. Container restrictions are probed before accepting work.
- Stop participation, quit the app and wait for shutdown. Have the operator run `python scripts/demo/controller.py --profile $controller revoke laptop-02`. From **Windows Settings → Apps → Installed apps → GRID Worker → Uninstall**, select the data-removal checkbox only if retiring the private profile and files. Otherwise the profile and remembered install location remain. If Windows reports a lock, wait for the app and file scans to finish and retry. Uninstall does not revoke credentials. Remove unused GRID runtime entries through **Runtimes** before uninstalling, then remove the dedicated `grid-desktop` image in Docker Desktop only if no longer needed. Shared Docker, WSL and WebView2 installations remain.

## Qualification

[Phase 51 evidence](PROJECT_STATE.md#phase-51--windows-worker-installation) · [Pairing protocol and limitations](adr/0045-desktop-invitations.md) · [Build instructions](DESKTOP.md#install)

On clean accounts test missing prerequisites, declined prompts, pairing across two laptops, blocked broadcasts with manual fallback, Wi-Fi interruption and rejoin, tray stop, opt-in sign-in without participation, upgrade and removal including profile deletion. Confirm controller revocation separately. These checks remain pending.
