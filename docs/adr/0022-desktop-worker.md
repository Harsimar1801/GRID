# 0022 · Local worker supervision

Accepted 2026-12-14. Extends [worker credentials](0006-worker-security.md), [isolation](0010-worker-isolation.md) and [power policy](0019-worker-power-policy.md).

## Decision

The operator console and the worker desktop have separate static frontends. The Tauri application embeds the worker UI, permits only local application navigation and exposes three application commands for reading a snapshot, saving a profile and controlling participation. There is no webview filesystem, shell, arbitrary executable, operator API or generic network capability. Native code only launches the installed sibling Go executable with the fixed `--desktop` argument. Both executable files, installed UI, the operating system account, the Docker CLI on the trusted PATH, the local engine and the account's data directory are trusted. This boundary cannot defend against a compromised desktop account or tampered installation.

The profile uses an exclusive instance lock and same-directory temporary-file replacement. It stores settings, the public worker ID and certificate fingerprint. Enrollment and participation state are separate. Participation, consent, automatic startup and execution history never persist. No startup registration is offered. Explicit enrollment registers with execution disabled and immediately leaves. The Go agent resolves the worker ID from the approved certificate, verifies the chain and checks the enrolled fingerprint on start. Changing the address clears the binding. The deployment must protect the bundle, including its trust anchor, against local modification.

One bounded JSON request goes over anonymous stdin. The Go entry point ignores environment-based participation, credentials and .env configuration. It uses shared validation and the existing verified gRPC client. Closing the write handle cancels the process context, including after parent loss. Rust reads structured events on a separate thread and exposes only selected fields and the latest 150 entries in memory. It waits for child exit during normal shutdown. No credentials, lease tokens, raw dataset contents or raw container output are part of the renderer protocol.

## Consequences

A dedicated worker identity is required per participating instance. The UI cannot adopt an existing CLI process. Worker execution requires explicit confirmation on every launch. A pause request uses the agent's local pause file. The worker checks it before polling and on power samples. A claim already in flight can arrive during a pause. Existing batch, checkpoint and retry rules govern graceful drain. Stop cancels local work and attempts departure. Unreported ownership remains fenced until controller recovery. A disconnected or killed client cannot guarantee remote acknowledgement or successful container cleanup.

Rust samples aggregate host CPU and memory locally even with participation off. Go owns hardware reporting to the controller, battery restrictions, reconnects, isolation and execution. The UI can miss very short tasks between refreshes. Native title and tray status track active execution directly, and events remain in the session log. See the [installation and behavior guide](../DESKTOP.md).

