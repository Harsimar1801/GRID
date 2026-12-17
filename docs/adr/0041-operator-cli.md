# 0041 · Operator command-line client

The operator CLI uses the existing authenticated HTTP API for cluster overview, runtime inventory, workload control, event replay and downloads. Private worker mTLS, controller-side approvals and task fencing continue to govern execution. The CLI opens no listener. Existing gRPC dataset commands retain their environment configuration.

Store controller origins in profile files under the OS user configuration directory. Bind saved credentials to the profile and canonical controller origin. Use current-user DPAPI on Windows and the user's Secret Service on Linux. Prefer an injected environment token for headless sessions. Login reads a token through stdin and verifies it before persisting. Remote HTTP is rejected. HTTPS uses system trust with normal certificate verification. The HTTP client ignores proxy environment variables and rejects redirects, so a response cannot redirect a bearer token elsewhere.

Downloads use an explicit local path, temporary staging, streaming SHA-256 and length verification, and an atomic no-clobber hard link on the destination filesystem. SSE reads use the current job and task scope, bounded frames and a durable cursor. The client sends no interactive execution input.

[Operator usage](../CLI.md)
