# 0023 · Prototype 1 data delivery and local participation

Accepted 2026-12-15. Extends [worker credentials](0006-worker-security.md), [attempt fencing](0020-execution-consistency.md), [console projections](0021-computing-console.md) and [desktop supervision](0022-desktop-worker.md).

## Decision

- Keep the public loopback feed for local viewers. Limit it to job ID, state and partition totals. All computed values, including the legacy line count, require operator access.
- Keep the deployed trust model of one administrative domain. A participating worker can read the complete assigned partition, including the prefix of a resumed partition. Each managed range must match its declared length and the combined bytes must match the immutable partition digest before the first worker message. Keep up to 1 MiB in memory per managed transfer and use a private temporary file above that, subject to the existing 256 MiB partition limit. Eight transfers can stage or deliver concurrently per controller. A busy controller returns a transient status. Legacy operator-specified `datasets/` keys have no pinned digest.
- Acquire the registered worker row under the credential lock before reading task eligibility in a fresh PostgreSQL statement. Check session, running parent and task, live attempt, fence and expiration again per chunk. Release database locks before storage and network I/O. A 15-second stalled send ends the RPC. Already-authorized bytes in flight cannot be recalled.
- Limit each HTTP handler instance to two concurrent global reductions or artifact downloads combined. Excess requests receive HTTP 429. Use the transfer deadline for aggregation as well as downloads. This limits competing scratch files and long-held database readers.
- Require TLS for configured object storage outside loopback. Desktop worker dialing checks the approved fingerprint on the actual client certificate and trusts only its direct signing CA for the server. The packaged desktop supports the existing directly issued local bundles.
- Recheck local pause and power restrictions after the start acknowledgment and before reading input. Check the pause file directly at intermediate batch boundaries. Keep existing graceful drain rules for ongoing work and existing attempt accounting.

## Consequences

Staging adds local I/O and delays the first byte. Temporary space, restrictive host permissions and cleanup after abrupt process loss remain operator responsibilities. This revision adds no schema or protobuf changes. It leaves database ownership, recovery, retry limits, the possibility of repeated computation and the trusted private cluster scope unchanged. See the [audit](../SECURITY_AUDIT.md) for evidence and residual risk.
