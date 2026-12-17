# 0034 · Offline software build profiles

Accepted for private Prototype 2 testing.

An operator selects an exact build by digest. The controller and worker owner independently install matching approvals and image registries. An approval binds a single worker ID, project ZIP digest, build tool and version, local image ID, CPU, memory and deadline. The existing private authenticated claim, task lease, attempt ordinal, cancellation and immutable result receipt apply. Migration 025 permits one non-checkpointed, dataset-free build task. Prototype 1 remains unchanged.

Build files are programs. Accept only the [v1 descriptors](../BUILD_WORKLOADS.md), declared project sources and a dependency-free manifest. Never invoke the project's wrappers, script hooks or package managers on the host. Invoke fixed commands inside the isolated runtime only. The Node build script runs inside that container and is untrusted. A tool failure is a completed diagnostic receipt with a nonzero build exit. No output artifact or cache entry is accepted for that failure.

Cache only successful complete receipts. Scope the content key to the entire approval and embedded runner. Store one entry per profile under the existing private runtime lock and budget. Before reuse, check the ZIP, live image, profile, version, keyed content digest, result shape and artifact SHA-256. A damaged entry is a miss. An unreadable or nonregular cache path fails closed. Use atomic replacement. Changes to execution semantics outside the runner require a key version bump.

The cache grants no task ownership. A later authorized attempt can reuse a complete local build even if the prior report never committed. The controller independently validates the approval binding and checksums and fences every report. Trust the worker account and local Docker authority. A checksum cannot establish honesty, hermeticity or deterministic output. No shared cross-worker cache, general dependency resolution, provenance attestation or process migration is introduced.
