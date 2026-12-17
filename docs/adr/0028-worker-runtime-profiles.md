# 0028 · Worker runtime profile inventory

Accepted for Prototype 2 development.

Each host loads an owner-local versioned allowlist of runtime kinds and immutable local Docker image IDs. The controller has its own allowlist. Neither policy distributed through GRID nor worker self-reporting grants job execution. A worker owner may explicitly prepare a preloaded image by approving its reviewed ID through the local CLI.

Preparation validates the local Linux image, account size and owner budget. It runs a fixed version probe inside a restricted container. Docker retains its layers under a private tag. Atomic local receipts track preparation and storage reservation. Probe restart and cleanup use the receipt's unique container name. Cleanup verifies the image ID and releases only the owned Docker tag. Daemon-wide storage remains under the owner's control.

The agent refreshes read-only diagnostics on its existing connection. Reports carry the authenticated worker identity and active registration. PostgreSQL stores the latest snapshot and the database observation time. Re-registration clears the old snapshot. Authenticated REST reads withhold expired and inactive inventory and filter against the current approved image IDs. The reports are advisory. Future runtime adapters must independently enforce the immutable image and all execution grants at claim and launch.

See [runtime profile setup](../RUNTIME_PROFILES.md) and [the workload contract](0027-workload-specifications.md).
