# 0006 · Worker credentials and stream authorization

Accepted 2026-12-14. Supersedes the shared worker bearer assumption in [0003](0003-local-stack.md) and [0004](0004-controller-lifecycle.md). Extends [0005](0005-worker-telemetry.md).

## Trust boundaries reviewed

| Boundary | Earlier exposure | Current decision and remaining assumptions |
| --- | --- | --- |
| Controller address | Plaintext gRPC exposed messages and reusable credentials | TLS 1.3 and a dedicated CA pool. Clients verify the chain and server SAN. Development listeners bind to loopback |
| Worker registration | A token holder could assert any worker ID and replace its session | A verified client leaf carries the worker ID. PostgreSQL also checks the exact leaf fingerprint. A stolen bundle allows impersonation until revocation or expiry |
| Operator authority | Worker and operator used the same token | The operator CLI sends a bearer token over verified TLS. Workers use a separate certificate path. Operator jobs and worker calls have distinct authorization rules |
| Task results | A leaked lease could authorize reporting by another participant | The authenticated worker must own the task and present the correct unexpired lease. Revocation blocks new reports. Outputs remain self-reported |
| Telemetry | A snapshot could be stale or associated with replaced credentials | Every frame checks sequence, identity, registration session, expiry and authorization. Snapshots carry receipt time. Hardware values remain self-reported |
| Local REST and infrastructure | Local processes can read the console feed. Development database and S3 accounts have broad privileges | REST remains loopback HTTP with a bearer-protected operator surface and read-only public projection. Compose dependencies remain local. Network isolation and scoped data-plane credentials are prerequisites for multi-host operation |

## Enrollment and revocation

A local administrative command issues a certificate and inserts a pending, time-limited approval. The first valid RegisterWorker call activates the fingerprint and updates membership in one transaction. A lost response can be retried with the same certificate. Re-registration rotates the session and resets heartbeat_at. Legacy sessions are closed by migration 004. Existing job and task state survives migration.

A common gRPC listener serves operator and worker clients. It verifies any client certificate offered during the TLS handshake. Every worker method additionally requires a verified peer chain. The worker interceptor binds the claimed name to the signed client identity. The controller rejects unapproved, expired and revoked registrations and stale sessions. The existing unary telemetry RPC follows the same authorization path as the stream.

Authorization locks the credential before worker, job and task rows. Revocation takes an exclusive credential lock, marks departure and commits atomically. Operations serialized before revocation may complete. Subsequent operations are rejected, including on pre-existing connections. A replacement requires explicit revocation and a new fingerprint. Database administrators and in-process repository callers remain trusted. The signing key and database approval authority should be isolated from workers. Logs include worker IDs and status codes while excluding private keys, bearer tokens, lease IDs, session IDs and raw frames.

## Liveness

The worker sends a heartbeat immediately and every ten seconds on a bidirectional gRPC stream. Telemetry uses the configured sampling interval. The server acknowledges individual committed frames in order. Invalid payloads and sequence errors terminate the stream. Worker exchanges have a five-second timeout, controller streams have a forty-second inactivity deadline and unary RPCs have bounded contexts. Controller drain closes active streams. Transient failures trigger the existing capped backoff with jitter and fresh registration. Authentication rejection stops the worker. Heartbeats record last contact independently from task recovery. Session expiry based on missed heartbeats remains future work.

The setup uses the standard Go TLS verifier and gRPC transport credentials. [Go TLS reference](https://pkg.go.dev/crypto/tls) · [gRPC authentication guide](https://grpc.io/docs/guides/auth/)
