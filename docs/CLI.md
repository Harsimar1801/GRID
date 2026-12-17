# GRID command-line interface

Build from the repository root with Go 1.26 or later.

```powershell
go build -o grid.exe ./cmd/grid
.\grid.exe --help
```

```sh
go build -o grid ./cmd/grid
./grid --help
```

## Connect and authenticate

The default profile connects to `http://127.0.0.1:55052`. To select a different controller, save its origin under a named profile. Put `--profile NAME` before the command. Use a literal loopback IP for local HTTP. A remote operator origin requires HTTPS and a certificate trusted by the operating system.

```powershell
.\grid.exe --profile lab profile set http://127.0.0.1:55052
Get-Content -Raw .grid/operator.token | .\grid.exe --profile lab auth login
.\grid.exe --profile lab auth status
.\grid.exe --profile lab cluster status
```

```sh
./grid --profile lab profile set http://127.0.0.1:55052
./grid --profile lab auth login < .grid/operator.token
./grid --profile lab workers list
./grid --profile lab runtimes list
./grid --profile lab runtimes list worker-1
```

For a LAN kit install, use the token in the controller's `certs/operator.token` instead of the source checkout path. Login validates the token against the controller before saving. Windows encrypts it for the current user with DPAPI. Linux uses `secret-tool` from libsecret and requires an unlocked Secret Service in the user session. Headless automation can inject `GRID_TOKEN` for the invocation. The environment value takes precedence over saved credentials. Use `auth logout` to remove the selected profile and origin's saved token. Controller-side revocation requires controller administration. To retire credentials for a previous origin, log out before changing the profile.

## Package and submit

For a first run use the [matrix demonstration](PROTOTYPE_2_DEMO.md#4-submit-and-verify). It builds a specification using the approved invocation digest and shows how to obtain the job, task and artifact entry identifiers. To change runtimes, use the input kind from that runtime's tutorial. Keep the receipt's program exit code with the GRID task state.

`grid project pack ./my-project ./project.zip` validates a directory containing `grid.json`, creates a ZIP and prints its SHA-256. The ZIP can go through the existing approval workflow. Packaging grants no execution permission. Use the existing managed dataset upload or approved project preparation before submitting a specification. Runtime and resource choices must meet the controller and worker approval rules. [Project packaging](PROJECT_PACKAGING.md) · [Workload specifications](PROTOTYPE_2_ARCHITECTURE.md#versioned-workload-contract)

```sh
grid --profile lab workload submit spec.json --idempotency-key analysis-01
grid --profile lab workload status JOB_ID
grid --profile lab workload status JOB_ID --tasks
grid --profile lab workload logs JOB_ID TASK_ID
grid --profile lab workload logs JOB_ID TASK_ID --after 42 --follow
grid --profile lab artifact list JOB_ID TASK_ID
grid --profile lab artifact download JOB_ID TASK_ID ENTRY_ID ./result.bin
grid --profile lab artifact download-job DATASET_JOB_ID ./merged.csv
grid --profile lab workload cancel JOB_ID
```

Use the job ID from submission, task ID from status and entry ID from the artifact manifest. Reuse the same idempotency key and specification after an uncertain submission response. Logs show retained events for supported runtime tasks. A snapshot ends ordinary log viewing. Follow mode reconnects using the last cursor and exits on a terminal event, repeated connection failure or Ctrl+C. A gap reports expired history.

Controller responses are JSON and logs are newline-delimited JSON. Errors go to stderr and exit with a nonzero status. Artifact bytes stream to a temporary file alongside the destination. The CLI checks the controller's length and SHA-256 before publishing the file. Use a destination on a filesystem that supports hard links, such as NTFS or ext4. Existing destinations are protected. Treat downloaded outputs as untrusted.

The original `grid demo`, `grid submit` and `grid inspect` commands retain their gRPC and environment configuration. They use the same separate dev setup described in the repository README. [Local setup](../README.md#run-a-local-cluster)
