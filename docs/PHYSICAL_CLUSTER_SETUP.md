# Set up a private GRID test cluster

**Pending physical verification.** This kit runs the Prototype 1 dataset trial. For a Prototype 2 runtime review, build the controller and workers from the same source and begin on loopback. Use separate identities and bundles for additional workers. Install approvals separately on the controller and under each worker owner's control. [Prototype 2 demo](PROTOTYPE_2_DEMO.md) · [Release gates](PROTOTYPE_2_RELEASE_NOTES.md)

Use one controller and two or more consenting workers on the same private Wi-Fi or Ethernet segment. The example controller has 192.168.50.10 and the three workers have 192.168.50.21 through 192.168.50.23. Replace these addresses with your private assignments. A DHCP reservation prevents the controller certificate becoming invalid when the lease changes. Use ports 55051 for worker gRPC and 55052 for the controller-local browser or operator API.

For Windows x64 workers use the [terminal-free setup wizard](WINDOWS_WORKER.md). The Python worker requirements below apply to the portable kit. The wizard uses the additional temporary invitation ports documented in its guide.

## Prerequisites

- Use a reviewed copy of this repository. The controller and kit builder need Go 1.26 or newer, Python 3.12 or newer, Docker with Linux containers and Docker Compose v2. Worker hosts need Python 3.12 and Docker, plus the helper files below. Worker kits support Windows and Linux amd64. Build and operate on hosts where you have permission to use Docker. The current sandbox uses the local standard Docker socket or named pipe. Docker access on Linux can carry root-level privileges. See [Docker Engine post-installation guidance](https://docs.docker.com/engine/install/linux-postinstall/).
- Verify with go version, python --version, docker version and docker compose version. The kit build and worker install also check local Linux containers, cgroup v2, CPU quotas, memory/swap accounting and PID limits. The worker probes the effective sandbox before claiming tasks.
- Use a fresh trial profile and separate data from any existing deployment. Stop other GRID stacks that use the same development ports before startup. The trial creates dedicated Compose volumes. Allow space for the Docker images, generated corpus, verified outputs, object storage, temporary input and evidence. Run one worker profile per physical host.
- Use owner-only storage. On Windows the examples use the user's LocalAppData. Check its ACL before issuing credentials. On Linux run with umask 077 and create the parent with mode 0700. The trial only needs Docker and local files after the prerequisites and images are available.

## Start the controller

From the repository root in PowerShell on the controller:

~~~powershell
$base = Join-Path $env:LOCALAPPDATA "GRID-LAN"
New-Item -ItemType Directory -Force $base | Out-Null
icacls.exe $base
$controller = Join-Path $base "controller"
$rpc = "192.168.50.10:55051"
python scripts/demo/controller.py --profile $controller start --rpc $rpc
~~~

Review the icacls output before continuing. If the directory allows other local users to read it, use a private directory or have its owner restrict it. The launcher creates fresh secrets and a CA on first start, waits for Compose, then runs the controller in the foreground. Keep the terminal open. Omit --rpc for a loopback-only first setup. Reuse the same --profile and --rpc for restart. Use --build when updating a drained controller from an updated checkout. The trial uses a two-second heartbeat, suspects after three intervals, marks offline after six and leaves lease expiry on its separate 60-second clock.

On a Linux controller:

~~~sh
umask 077
base="$HOME/.local/share/grid-lan"
mkdir -p "$base"
chmod 700 "$base"
controller="$base/controller"
rpc=192.168.50.10:55051
python3 scripts/demo/controller.py --profile "$controller" start --rpc "$rpc"
~~~

### Firewall and Wi-Fi

The scripts make no firewall or router changes. Ask the network owner or computer administrator before creating a rule. On the controller only, allow inbound TCP 55051 on the private interface from the test worker IPs. Leave TCP 55052, 55432, 56379 and 59000 local. Worker connections are outbound. Keep router port forwarding off and use a private segment without Wi-Fi client isolation.

- **Windows**. Open wf.msc, then Inbound Rules → New Rule → Custom. Select the trial controller executable under the profile, TCP with local port 55051, Scope with the controller LAN address and the exact remote worker addresses, then Allow the connection and the Private profile only. Name it GRID LAN trial. Disable or remove that rule when done. See the [Windows Firewall rule wizard](https://learn.microsoft.com/en-us/windows/security/operating-system-security/network-security/windows-firewall/configure).
- **Linux with active UFW**. With explicit authorization, add one rule per worker, substituting the correct interface and addresses. Example: sudo ufw allow in on enp3s0 from 192.168.50.21 to 192.168.50.10 port 55051 proto tcp. To remove, use the same rule with sudo ufw delete allow. On other firewalls follow the administrator's equivalent procedure.

## Build and transfer the worker kits

In a second controller terminal:

~~~powershell
$base = Join-Path $env:LOCALAPPDATA "GRID-LAN"
$controller = Join-Path $base "controller"
python scripts/demo/package_worker.py "$base/kits"
~~~

On Linux use python3 and "$base/kits". The output directory must be new. Transfer the receiver's platform ZIP, plus scripts/demo/worker.py, scripts/diagnostics/check.py and scripts/grid_lan.py from the same reviewed checkout or use the checkout on the worker. If copying just the helpers, keep their relative paths. Transfer the archive SHA-256 from the package_sha256 field in checksums.json through a trusted channel. The worker checks the archive and binary/image payload digests before using them. The kit build uses a separate Docker tag. The installer sets the pinned runtime tag and refuses to replace an unrelated pin unless the owner supplies --replace-image after stopping the other workers.

The replacement command retains the old image under grid-lines:previous-&lt;sha256&gt;. To revert, stop any trial workers and retag the retained image. For example, run docker image tag grid-lines:previous-REPLACE_WITH_OLD_DIGEST grid-lines:v1, then confirm docker image inspect grid-lines:v1 reports the profile's original pin.

## Enroll and run workers

Prepare the worker, its tools and kit first. Issue one ID and new bundle per device. First registration must succeed within ten minutes. This command creates only ca.pem, worker.pem and worker.key in the named bundle. Transfer those three files to the corresponding worker through a private authenticated channel or in person. Keep the CA signing key, server key, operator token and controller .env on the controller. After issuance move the signing key to owner-only offline storage if practical. Never reuse an ID or copy one worker's bundle to another worker.

~~~powershell
python scripts/demo/controller.py --profile $controller issue desk-1 "$base/desk-1-enrollment"
python scripts/demo/controller.py --profile $controller issue desk-2 "$base/desk-2-enrollment"
~~~

On Windows worker desk-1, put the bundle and ZIP in an owner-only transfer directory. Substitute the trusted SHA-256 before running:

~~~powershell
$base = Join-Path $env:LOCALAPPDATA "GRID-LAN"
$worker = Join-Path $base "desk-1"
$rpc = "192.168.50.10:55051"
$sha = "REPLACE_WITH_TRUSTED_WINDOWS_KIT_SHA256"
python scripts/demo/worker.py --profile $worker install "$base/grid-worker-windows-amd64.zip" --sha256 $sha --bundle "$base/desk-1-enrollment" --rpc $rpc --worker-id desk-1 --memory 128
python scripts/diagnostics/check.py tls --rpc $rpc --bundle "$worker/enrollment"
python scripts/demo/worker.py --profile $worker start --participate
~~~

On Linux worker desk-2:

~~~sh
umask 077
base="$HOME/.local/share/grid-lan"
worker="$base/desk-2"
rpc=192.168.50.10:55051
sha=REPLACE_WITH_TRUSTED_LINUX_KIT_SHA256
python3 scripts/demo/worker.py --profile "$worker" install "$base/grid-worker-linux-amd64.zip" --sha256 "$sha" --bundle "$base/desk-2-enrollment" --rpc "$rpc" --worker-id desk-2 --memory 256
python3 scripts/diagnostics/check.py tls --rpc "$rpc" --bundle "$worker/enrollment"
python3 scripts/demo/worker.py --profile "$worker" start --participate
~~~

Each start requires the owner's explicit --participate. Each worker contributes one sandbox CPU-equivalent, one task slot and the chosen memory cap. Hardware may differ across machines. Ctrl+C stops the foreground worker and attempts graceful departure. For later starts reuse the installed profile. If approval expires before registration, revoke the unused ID and issue a fresh bundle to a fresh destination. Use a new worker installation profile or remove the old one using the procedure below. A changed controller IP requires reissuing the controller identity and redistributing trust, for which a fresh trial profile is the simplest procedure.

### Diagnose

Run on the controller:

~~~powershell
$token = Join-Path $controller "certs/operator.token"
python scripts/diagnostics/check.py cluster --token-file $token
~~~

A registered worker should show a recent heartbeat and hardware profile. ONLINE and BUSY are normal. Check health_reason, telemetry_expired, overloaded and draining in the JSON. A TCP timeout points to routing, Wi-Fi isolation, the firewall or listener binding. TLS verification failure points to the IP SAN, CA, clocks or client key. A successful TLS diagnostic checks transport only. Inspect worker logs and the registry for enrollment expiry, a mismatched worker ID, revocation and sandbox probe failures.

### Stop, revoke and uninstall

1. Stop the trial worker with Ctrl+C and wait for it to exit. On the controller run python scripts/demo/controller.py --profile $controller revoke desk-1.
2. On that worker run python scripts/demo/worker.py --profile $worker uninstall --confirm-stopped-and-revoked. This runs offline profile-scoped container/staging cleanup under the same lock as execution, then removes the worker and its enrolled credential files. If cleanup fails, restore Docker access and retry. The separate cleanup command only reconciles owned containers and task staging. Remove any original transferred enrollment copy from the receiving device through its owner. Keep or remove the remaining profile and ZIP manually after reviewing their contents.
3. Stop the controller with Ctrl+C. Then run python scripts/demo/controller.py --profile $controller down. Compose volumes and shared Docker images are retained. Disable the trial firewall rule if you created one. Linux uses the same commands with python3 and the Linux path variables.
