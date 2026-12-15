# Local controller and worker certificates

Run these commands from the repository root with Go 1.26+ and the [local Compose configuration](../README.md). The example uses a local CA and one worker on the same development machine. A separate operator terminal handles signing and revocation.

## First setup

Use an owner-only directory for development credentials. On Windows restrict the directory ACL to the development account. On Linux use a private directory with mode 0700. The default directory is `.grid`. A custom `GRID_TLS_DIR` selects a different directory. The generator uses exclusive file creation and private file modes. Windows access follows the filesystem ACL.

In the operator terminal, start the dependencies, create the CA once and provision one worker. Issuance applies the database migrations and records a ten-minute approval against the worker ID and SHA-256 leaf fingerprint.

```sh
docker compose up -d --wait
go run ./cmd/grid-cert init
go run ./cmd/grid-cert issue .grid/worker
go run ./cmd/controller
```

Use the same `GRID_WORKER_ID` for issuance and startup. With an empty ID the issuer reads or creates the local profile UUID using `GRID_WORKER_STATE_DIR`. The issue command prints the public worker ID. An existing explicit ID takes precedence. For several workers, use distinct IDs, profile directories and bundle paths.

Within ten minutes, in a new worker terminal, opt in and point the worker at its bundle.

```powershell
$env:GRID_TLS_DIR = ".grid/worker"
$env:GRID_PARTICIPATE = "true"
go run ./cmd/worker
```

On Linux the corresponding command is `GRID_TLS_DIR=.grid/worker GRID_PARTICIPATE=true go run ./cmd/worker`. The controller address must match the certificate. The local certificate covers `127.0.0.1`, `::1` and `localhost`. The default is `127.0.0.1:55051`.

Check the [operator worker listing](CONTROLLER_API.md) for the ID, heartbeat and telemetry timestamps. On subsequent starts run only the controller and worker with their respective directories. The first successful registration consumes the approval window. Subsequent sessions require the same approved leaf and proof of private-key possession.

## File ownership

| File | Owner and use |
| --- | --- |
| ca.key | Signing authority only. Keep offline between issuance operations |
| ca.pem | Public trust anchor distributed through a trusted channel |
| controller.pem and controller.key | gRPC controller, server authentication only |
| operator.token | Controller, operator CLI and authorized local REST clients |
| worker.pem and worker.key | One opted-in worker, client authentication only |

The issuer creates the worker's private key locally. Provision only its three-file bundle containing ca.pem, worker.pem and worker.key. Keep the signing key, operator token, controller key, database credentials and root development environment confined to the operator machine. A real deployment needs separate accounts or hosts to enforce this isolation. The local setup shares the operating-system user for convenience.

With the default configuration the operator CLI and controller read the random operator.token file. An explicit private `GRID_TOKEN` override applies to both operator clients and the controller. The original public sample token selects the generated file. Worker RPCs use certificates exclusively. Keep credentials out of command arguments, logs, version control and screenshots.

## Revocation and replacement

In the operator terminal use the public ID printed at issuance. For a worker named desk-1 run

```sh
go run ./cmd/grid-cert revoke desk-1
```

Revocation works for pending and active credentials. The next worker operation is denied, including on a live stream. The agent sends heartbeats every ten seconds and stops on authorization rejection. The registration records the departure immediately. Previously issued task leases follow their existing expiry and recovery rules.

To replace a lost, expired or revoked credential, revoke the existing ID first. Set the same ID or use its original worker profile. Run `go run ./cmd/grid-cert issue .grid/worker-next` with a fresh destination. Launch the worker with the new bundle within ten minutes. If issuance reports an approval failure, the new files are unusable until a fresh issuance succeeds. Check the database and current ID before revoking an existing credential.

The development CA lasts two years, the controller leaf six months and worker leaves thirty days, bounded by CA expiry. To rotate a development CA, initialize a fresh private directory, redistribute the new trust anchor, revoke and reissue worker credentials, and restart the controller and clients using the new files. Removing a compromised signer requires replacing the CA and all affected credentials.

## Troubleshooting

- If startup fails while loading certificates, check the selected directory, filenames and file access. Verify that the certificate and key belong together.
- If the worker keeps reconnecting, check the port, system clocks, trusted CA, controller availability and hostname against the server SANs.
- If a worker is rejected, check its ID, approval time, active certificate and revocation state. For an expired approval, use the replacement procedure.
- Migration 004 retires registration sessions from older binaries. Upgrade both processes and issue credentials before resuming participation.

The controller binds to loopback by default. The private trial uses `grid-cert init-lan PRIVATE_IP` with a fresh profile and enables worker-only gRPC by explicit opt-in. See the [private cluster procedure](PHYSICAL_CLUSTER_SETUP.md) and [transport decision](adr/0025-private-lan-worker-listener.md).
