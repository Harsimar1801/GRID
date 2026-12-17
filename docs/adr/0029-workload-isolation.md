# 0029 · Worker isolation and code authorization

Accepted for Prototype 2 development.

Treat the submitter, files, programs and all job metadata as untrusted. Inventory and job execution require separate decisions. Even an authenticated controller cannot turn a prepared interpreter into an execution adapter. The worker rejects unknown assignment extensions and adapter identifiers before attempting to stage data. Changes to assignment fields require a coordinated capability rollout. The signed project path continues to select one reviewed dataset operation.

Use a shared, restrictive container policy for dataset jobs and local runtime checks. Run only by immutable local image ID. Limit writable storage, processes, memory, CPU, file descriptors and time. Never forward operator arguments, environment entries or host directories. The existing dataset path retains its private read-only file mounts. Runtime checks have no bind mounts.

Allow the owner to run a single compiled-in Python isolation check against a locally prepared image. Bind consent to the runtime, exact image and exact program bytes for that invocation. A positive result grants no future permission. Remote program admission remains closed pending independent security review and platform verification.

See [threat model and verification](../PROTOTYPE_2_SECURITY.md), [runtime profiles](0028-worker-runtime-profiles.md) and [signed projects](0026-signed-projects.md).
