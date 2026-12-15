# 0011 · Adaptive placement on durable pull claims

Accepted 2026-12-14. Extends [task queue delivery guarantees](0009-task-queue.md).

The controller ranks recently polling workers while holding the selected parent job lock. Every claim still requires the caller's valid session, credentials and free worker slot. A winner commits the lease, attempt ID, assignment timestamp and scheduling explanation together. Losing polls preserve their interest without reserving tasks. This avoids preassigning work to registered workers that provide telemetry alone.

The controller derives historical performance from attempt outcomes and measures input-stream overhead at FetchInput. It looks up best-effort size hints at submit. Input bytes and credential access use the existing lease scope. Size hints guide estimates. Input integrity and durable manifest retention remain separate concerns.

The hard eligibility rules, ranking formulas, normalization and deployment settings are defined in the [scheduler guide](../SCHEDULING.md). A configured fairness threshold can override placement scores. PostgreSQL retains exclusive authority over ownership.
