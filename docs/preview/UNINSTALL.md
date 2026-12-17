# Stop, back up and remove GRID

## Retire a worker

1. Stop participation. Cancel any jobs that should also stop running elsewhere. Withdraw runtime approvals and revoke the worker ID in the controller.
2. Remove unwanted runtime cache entries in **Runtimes**. Disable the optional sign-in launch in **Setup & startup**. Quit from the system tray.
3. In Windows **Settings → Apps → Installed apps**, uninstall **GRID Worker**. Select the application-data removal option only when retiring the saved identity and preferences. The local profile is under `%LOCALAPPDATA%\local.grid.worker`.
4. Review any remaining Docker images. Remove only images you own that no other workloads use. Docker Desktop, WSL and WebView2 are shared prerequisites.

## Back up the controller

Finish work and stop workers. Choose **Stop services** and check that the controller project's containers are stopped in Docker Desktop. Record the project and volume names. Keep a coordinated backup of the following items on encrypted storage.

- The complete private `%LOCALAPPDATA%\GRID-LAN\controller` folder including hidden configuration and certificates.
- Both stopped Docker volumes for the same project, ending in `_pgdata` and `_objects`. Export both at the same point in time. Redis is disposable.
- The matching installer version and checksums.

Rehearse recovery on an isolated host with the same platform and profile path. Restore the profile to its original path and reconnect the original address. Prepare services without starting them. Check that the project identity matches. Import each archive into its new empty matching volume through Docker Desktop. If the tooling lacks export or import support, consult the storage administrator. Never overwrite live volumes. Start services, verify downloads and reapply any revocations made after the backup before permitting network access. Backup restoration remains unverified in this preview.

## Remove the controller

Close GRID Controller after stopping its services. Uninstall **GRID Controller** through Windows Settings. Uninstallation retains the profile, data volumes and downloaded images. Retiring those records is a separate, destructive administrator decision. Keep verified backups until the owner has confirmed the retention policy.
