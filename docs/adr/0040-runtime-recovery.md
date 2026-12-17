# 0040 · Retry authorization and application recovery

Accepted for Prototype 2 private testing on 2026-12-16.

## Decision

Preserve [the session and attempt fence](0020-execution-consistency.md). Execution may repeat after uncertain delivery. Only an immutable, successful attempt can supply an accepted result. An operator must explicitly permit replay of a general-purpose invocation by setting both an attempt budget above one and `side_effect_free: true`. Neither a worker failure classification nor a missed heartbeat supplies that permission. Network, host filesystem and command restrictions still apply. The operator declaration is a trust decision, not proof of program behavior.

The versioned submission, legacy Python route and PostgreSQL submission code use the same effective policy. Keep the original idempotency digest for previously defaulted submissions. Never widen an old receipt on replay. Clamp legacy general-purpose budgets to one at read, claim and failure resolution. Migration 030 closes previously queued runtime retries as failed with a journal event. These adapters have exactly one task per job. Existing live leases can finish. Leave legacy dataset and signed CSV rules unchanged.

## Boundaries

1. Persist stage entry separately from best-effort monitoring. The task's started and successful outcome transactions record preparation and committed receipt. Synchronous private worker reports mark input, compilation, build, run and publication where applicable. PostgreSQL serializes these reports with cancellation and expiry. They grant no execution rights and never extend leases.
2. On expiry or retryable failure, reuse the existing backoff queue, owner and runtime filters. Revalidate the prepared image, local archive and dependency evidence on the replacement. Re-fetch managed input through the new attempt. Missing resources require owner action or another approved worker. Never install software automatically.
3. Reuse the existing whole-result checkpoint for a successful offline build. Verify the exact approval and embedded artifact before atomically writing the closed attempt, receipt and checkpointed task. The recovery sweep verifies the digest and promotes this stage without another build or worker. Preserve the checksum-verified local build cache as an optional optimization before the receipt arrives. An incomplete build has no portable intermediate. Do not transfer a compiled executable to run on a different worker.
4. For long seeded Monte Carlo jobs use a versioned prefix of completed samples and integer hits. The private report carries only counters. Verify exactly one bounded interval using an independent scalar counter stream. Store SHA-256 over version, task, attempt, approval and both counters. The approval covers the seed, sample count, resources, image and eligible workers. Accept identical latest replay. Reject gaps, altered counts and stale owners. Check the remaining interval before accepting a resumed result.
5. On claim, search failed attempts for the largest valid prefix. Skip incompatible or corrupt candidates. Pin a verified copy and the restoration event in the replacement claim transaction. Without a valid prefix, start at zero only within the permitted retry budget. The worker resumes NumPy at the next counter. The checkpoint represents application data only.

## Consequences

The stage journal has at most six rows per runtime attempt. The current ten-million-sample maximum permits up to 19 saved prefixes plus one restored copy per attempt. Rows follow task history and have no independent expiry. Scalar verification adds bounded controller CPU while holding execution locks. Each stage transition and prefix adds a synchronous RPC. Recovery can repeat unacknowledged work. Build promotion can wait one sweep interval. A damaged committed receipt blocks promotion for investigation.

[Artifact publication](0039-workload-artifacts.md) retains its existing two storage paths. A small output and its digest commit together in PostgreSQL. Download manifests are derived on demand. Video bytes are staged privately and their manifest becomes visible in the result transaction. PostgreSQL and object storage do not share a distributed transaction. Interrupted uploads can leave unreachable objects until cleanup.

No exactly-once execution, cross-host filesystem restoration, memory migration, external-side-effect rollback or automatic program checkpoint API is promised. See the [operator guide](../RUNTIME_RECOVERY.md).
