# 0050 · Controller-planned application graphs

Accepted for the first Prototype 3 development slice. Extends [0020](0020-execution-consistency.md) and [0049](0049-private-wan-transfers.md).

## Decision

Use the current job as the application parent and one existing task per node. A compiled decomposer binds the versioned application kind, operation, source partitions, ordered edges and retry budgets at submission. No client-defined graph, command, endpoint or worker-to-worker grant enters the queue. Start with a reduction tree using the approved predefined runtime.

Use the existing unique job-local ordinal as the edge target. Strictly increasing predecessor lists point only backwards. A single reachable sink and bounded fan-in make validation, deterministic replay and cancellation tractable. PostgreSQL commits the entire graph with the submission reservation. The migration leaves legacy nodes with null dependency metadata. Drain work and upgrade controllers together before submitting graphs.

## Consistency and trade-offs

Under the parent lock a node can lease only after every predecessor reaches completed. Scheduler candidates, elastic routes, lease writes and a database trigger check readiness. The controller reads committed receipts in ordinal order, verifies each SHA-256 and pins the derived input with the first lease. A retry must reproduce those bytes. Only the authenticated current attempt can fetch the derived input through the existing transport. Verification of a result hash cannot establish honesty of its producer.

Preserve single-success fencing and checkpoint selection at claim time. A cancelled node propagates to pending descendants in the same transaction. Unrelated branches can finish. Exhaustion fails the job under the existing rules. Corruption of a required immutable dependency fails the graph and leaves previously completed tasks intact. No compensation of external effects or process migration.

This trades a bounded amount of PostgreSQL work per claim for restart safety without a second scheduler, peer listeners or a mutable ready queue. Large source objects stay in object storage. Joins use small structured receipts and inline inputs only. Any larger intermediate format or new authority requires separate review.
