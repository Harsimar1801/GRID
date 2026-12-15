# 0001 · Authoritative execution and retry semantics

Accepted for Prototype 1 on 2026-12-14.

A worker can disappear after receiving a task or after submitting its result. A pub/sub message may arrive late or never arrive. GRID needs a single durable answer about committed progress.

Use PostgreSQL transactions for the job, task and partition result. Acquire a transaction-scoped lock on the worker ID, lock one eligible parent with SKIP LOCKED, then issue a fresh lease UUID and expiry. All report and recovery operations lock the parent before changing children. This serializes each job's terminal decision and prevents sibling transactions from missing each other's completion. A partial unique index limits a worker ID to one active task.

Compare the lease and database clock in the final update. Expiry and retryable failure return work to the queue until the third failed attempt. A terminal failure fences incomplete siblings. Completed results survive. A lost acknowledgement may lead to repeated computation. It cannot increment a committed result twice. Clients may inspect the job after an uncertain report. Independent submissions can create duplicate jobs.

Redis pub/sub accelerates discovery of work after commit. A periodic database poll remains mandatory. This avoids a distributed commit protocol but adds idle traffic. Per-job locking limits peak scheduling throughput and calls for measurement before sharding. Use forward-only embedded migrations with a transaction advisory lock and checksum validation.
