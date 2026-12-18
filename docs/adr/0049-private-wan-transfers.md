# 0049 · Private WAN execution and verified transfer recovery

Extends [private transport](0048-tailscale-worker-transport.md) and [fenced execution](0020-execution-consistency.md) for Prototype 2.5.

## Decision

Reuse the worker mTLS connection. Do not add a public endpoint or ship object-store credentials to workers. New heartbeat and transfer fields are additive. Upgrade the controller and migrate the database before updating workers. A session’s estimated RPC round trip affects [placement](../SCHEDULING.md#formulas), elastic decisions and ETA. It cannot change authorization, priority, a deadline or the retry budget.

During an active attempt a transient heartbeat stream error can open a fresh stream with sequence one under the same registration. Idle or exhausted connections use normal registration backoff. A replacement registration fences all previous attempts. The watchdog still checks the lease while transferring and fails closed on loss of ownership. During input or output staging it can wait for transport readiness within the existing RPC timeout. A lost terminal Report acknowledgement permits only an identical receipt replay under the original identity.

Retryable worker operations use at most four retries with jittered exponential delays starting at 150–300 ms. Only Unavailable and DeadlineExceeded qualify. The enclosing deadline and local cancellation apply throughout. There is no automatic replay of enrollment, consent, claims or executable programs. PostgreSQL and the declared recovery policy remain authoritative after a prolonged outage.

| Transfer | Resume and integrity rule |
| --- | --- |
| Worker input | An optional byte offset requests contiguous positioned chunks and a final length and SHA-256 receipt. The controller restages the source, verifies managed input and hashes even the skipped prefix. It checks the current registration, credential and lease proof before each delivered chunk and the receipt. The worker appends only after a full write and requires EOF after the matching receipt. A suffix duration cannot train whole-partition throughput. |
| Approved project ZIP | Resume within the same owner-approved desktop operation. Recheck approval and credential on each request and chunk. Verify size, full SHA-256 and manifest before preparation. |
| Video output | After capability negotiation the controller sends the accepted byte count in gRPC response metadata. Only one writer may use an attempt. Match the full header including proof and result digest after reauthorizing ownership. Keep at most eight active or interrupted files of at most 64 MiB each. Interrupted files expire after 20 seconds idle. Verify media signature, full size and hash before existing fenced publication. A fragment cannot be downloaded or used as a checkpoint. |
| Operator artifact | Reauthorize and reverify the full managed object before serving one HTTP byte range. The CLI checks status, exact interval, length, checksum and strong ETag on resume, then hashes all bytes before publishing a new file. A changed response or revocation fails closed. |

## Security review and limitations

- The former private-worker predicate rejected approved overlay runtime calls. Require both the local socket and authenticated peer to use overlay IPv4 for that path. Continue checking the running Tailscale interface at startup and bind worker dials to it. All worker RPCs now check private peer scope. Worker configuration and dialing reject public, wildcard and arbitrary DNS targets. gRPC avoids environment proxies.
- Remote listeners require TLS 1.3 and verified worker certificates. Operator RPCs remain disabled there. HTTP, dashboard and packaged storage services remain local. No router, firewall, proxy, grant or enrollment changes are automatic. The administrator must restrict tailnet grants and approve devices. GRID cannot infer tailnet membership from an address alone.
- Credentials, leases, consent and checksums serve distinct purposes. A correct digest cannot prove that an authorized worker computed a correct answer. Worker-reported latency is advisory and may be wrong. Directional bandwidth is approximated by the same historical rate. The model cannot guarantee a task will finish inside a fixed lease.
- Resume cursors are local to one transfer and attempt. Process loss, reassignment or expiration can require retransmission. Controller shutdown discards upload fragments. Abrupt process death can leave temporary files requiring host cleanup. Small structured results still use atomic unary reports. Operator ranges apply to managed artifacts, excluding generated aggregate responses. Authorization cannot recall bytes already delivered.
- Local simulation covers dropped TCP, delayed acknowledgements and receipt checks. Verify real device grants, relay paths, churn and throughput on two independently connected consenting machines before relying on WAN behavior.
