# Troubleshooting

| Symptom | Check and next action |
| --- | --- |
| Checksum differs | Stop and obtain the exact preview file and trusted manifest again. Earlier internal worker packages may carry the same numeric version. |
| Unknown publisher | The installers are unsigned. Follow your administrator's policy. Do not disable system protection. |
| Worker window fails to open | Check WebView2, close any existing tray instance and restart the application. |
| Docker unavailable | Start Docker Desktop, wait for Linux containers, confirm Compose v2 and reopen GRID. If WSL needs a restart, finish it first. |
| Service preparation fails | Check internet access for first downloads, disk space and the local Docker context. Retry after resolving the reported error. |
| Controller fails to start | Check the selected network address and the port table in [Installation](INSTALLATION.md). Stop duplicate launchers. Preserve volumes and use the original profile and certificates. |
| Dashboard is read-only | On the controller PC use **Show token** and connect through **Settings**. Reloading a tab clears its credential. |
| Controller missing in discovery | Compare the address with the operator. Use manual entry, check peer isolation on Wi-Fi and confirm the operator has an active invitation. Loopback works only on the same PC. |
| Pairing fails | Check clocks, certificate address and the private network. Get a fresh code after expiry. If the certificate arrived, try **Retry enrollment**. Revoke a previously issued credential before replacing it. |
| Worker disconnected after pairing | Enrollment finishes in the stopped state. Review limits and explicitly start the intended participation mode. |
| Work stays queued | Check worker health, battery, current load, free RAM, contribution limits, runtime version and approval status. A stale lease may need to expire before reassignment. |
| Project rejected | Upload one inner project ZIP with a root grid.json. Verify its digest, supported sources, manifest and size. A project archive is limited to 16 MiB. |
| Runtime unavailable | Ask the operator for the exact reviewed local image. Verify the configuration ID, cache space and detected version, then repeat preparation and request approval. |
| CSV returns only a header | Check the case and spelling of the column and value. Try the exact example in [Quick start](QUICK_START.md). |
| Results unavailable | Check all tasks completed. Inspect failure events and retention status. Compare the downloaded bytes against the published digest before use. |

For a support request include the version, operation, sanitized status message and reproduction steps using the examples. Omit tokens, invitations, private keys, host details, profiles, logs with input data and personal files.
