# Security and privacy

Use this preview only with trusted operators, consenting owners and non-sensitive sample data. A worker administrator can inspect assigned inputs and influence results. A controller operator can inspect cluster data, job logs and artifacts. Cryptographic checks protect identity and integrity within that trust model. They cannot establish whether a participating computer computed an honest answer.

## Access and consent

- The operator token grants cluster-wide administrative access. Keep it on the controller. The dashboard uses a loopback HTTP connection and holds the token in memory for the open tab. Protect access to the signed-in desktop. The viewer can see limited local status.
- Discovery is a connection hint. Verify the address independently. A private one-time code authenticates pairing, followed by TLS certificate validation and worker registration. Use one invitation per worker. Stop and revoke a lost device by ID.
- Participation and sign-in startup are opt-in. Choose contribution limits and battery rules. GPU inventory sharing is optional. GPU execution is disabled. The worker owner can stop the session. To stop a job cluster-wide, also cancel it from the controller. Revoke grants to prevent subsequent claims.

## Information handled

| Location | Information | Owner action |
| --- | --- | --- |
| Controller profile | CA private key, server identity, operator and service credentials | Restrict access and encrypt backups. Never distribute the profile. |
| Local database and object volumes | Worker IDs, machine and runtime capabilities, health, utilization, assignment and approval history, projects, inputs, checkpoints, results and logs | Review retained data. Remove datasets through the dashboard where available. Secure or retire old backups. |
| Worker profile and Docker | Enrollment keys, limits, optional image pins and caches, local history, temporary job data | Stop sharing, revoke access, clean caches and review remaining files before retiring a device. |
| Network | Private controller address during discovery, authenticated telemetry, assigned inputs and results | Restrict the network to intended devices. Initial dependency downloads may contact third-party vendors and registries. |

Log filtering is best effort. Programs can copy inputs to logs or outputs. Keep secrets out of filenames, arguments, source and inputs. Job receipts, approval records and backups can outlive individual downloads. Revocation cannot recall delivered bytes.

## Isolation limits

The worker uses reviewed images and restricts privileges, mounts, networking, runtime and resources. Docker and its kernel remain trusted. Containers share a kernel and have isolation limitations. Avoid hostile code, mixed-trust users and production secrets. Review image provenance and the entire dependency set independently. A content hash establishes byte identity only. Download artifacts for inspection and never launch them automatically.

An abrupt shutdown can leave temporary files, containers or staged objects. Check Docker Desktop and local storage after a crash. Protect the local account and keep the operating system, Docker and browser patched. Report suspected exposures privately to your administrator, revoke affected access and redact logs before sharing diagnostics.
