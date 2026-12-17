# 0027 · Versioned workload specifications

Accepted for Prototype 2.

The operator API has separate version numbers for the workload specification and for the adapter. A compiled registry maps the category and exact adapter version to one durable execution identifier. Discovery distinguishes registered adapters from those enabled by the current controller configuration. The expansion categories reserve names only.

Resolve and validate the submission before planning. The existing adapters and lease protocol remain authoritative for staged data and execution. Version 1 inherits the worker and lease timeout and forbids network and host filesystem access. Inputs are managed dataset IDs or the existing restricted dataset object keys. Adapter output and recovery capabilities are derived from the admitted job. Signed workloads still require the locally approved package and compatible enrolled workers.

Persist a read-only specification in a PostgreSQL `json` column in the transaction that reserves the idempotency key and creates the job and tasks. This preserves existing operation values such as an escaped NUL in a CSV filter. Existing job columns and manifests continue to govern scheduling and results. Migration 020 leaves old rows intact. The read API projects their known values without reconstructing missing planning settings. Existing endpoints and submission digests stay compatible because all requests reach the same canonical planning and storage procedures.

Another runtime needs an explicit reviewed registration and implementation, validated inputs and outputs, bounded resource use and a proven isolation model. A category name or a client-provided requirement cannot authorize execution. See the [workload contract](../PROTOTYPE_2_ARCHITECTURE.md#versioned-workload-contract).
