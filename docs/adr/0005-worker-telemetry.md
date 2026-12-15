# 0005 · Worker telemetry

Accepted 2026-12-14.

An opted-in worker reports metadata over gRPC after registration and then at the configured interval. A report must match the current registered session. PostgreSQL stores the latest snapshot and controller receipt time in one worker-row update. Replacement and departure use the same row, so an older session cannot overwrite data after a replacement or departure. The latest snapshot remains available across restarts and after departure. Use the timestamp to assess its age. Telemetry does not renew task leases or registration.

The operator worker listing exposes the latest snapshot under its existing bearer check. The collector excludes serial numbers, paths and full Windows device instance IDs. Protobuf optional fields preserve the difference between unavailable metrics and measured zero or false. The REST projection omits unmeasured fields within a snapshot and encodes 64-bit counters as decimal strings.

Static inventory and a short versioned single-thread SHA-256 benchmark are cached per process. Dynamic CPU use is calculated from OS counters across samples. The benchmark measures relative SHA-256 throughput and depends on current system load and hardware acceleration. The scheduler does not consume these profiles.
