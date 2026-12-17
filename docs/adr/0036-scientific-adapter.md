# 0036 · Bounded scientific calculations

Accepted for private Prototype 2 testing on 2026-12-16. [Setup and examples](../SCIENTIFIC_WORKLOADS.md)

## Decision

Use a single task with a typed numerical configuration, a SHA-256 approval and a bounded structured receipt. Migration 027 extends the standalone job constraint. No project archive, dataset fetch, command interpreter interface, shared disk, arbitrary program distribution or process checkpoint is required. This choice limits problem sizes to the existing 8 KiB invocation budget. Larger arrays need a separately reviewed immutable input and artifact design.

Each operator request names the exact approval twice, as the runtime digest and as the input reference. Only a named enrolled private worker with the matching local approval, runtime pin, owner-prepared cache and contribution limits may accept it. The approval covers numeric inputs, algorithm, seed where applicable, image ID, library versions and limits. The worker compares the full canonical configuration before starting. Runtime preparation probes NumPy and SciPy. A NumPy-only receipt needs owner reapproval.

The fixed Python runner reads JSON over stdin in a disposable Linux container. One PID, explicit numerical thread limits, a CPU quota, a memory and swap cap, bounded temporary storage and an execution deadline limit resource use. No host bind mounts, device requests or external network are needed. Cache locking serializes preparation, execution and cleanup. An unconfirmed cleanup invalidates the receipt.

## Numerical and execution guarantees

The worker and controller check the adapter, approval digest, operation, result length and finite numbers. Bounded Go checks use scalar matrix products, antiderivatives, sorted statistics with population variance, a linear system residual and the constrained quadratic vertex. The integration runner requires a finite error estimate and the solver rejects ill-conditioned matrices. Computations use binary64 with operation-specific tolerances. Different library builds and CPUs may round differently.

Monte Carlo uses a deterministic SplitMix64 stream. Starting at the approved seed, take successive high 31-bit x and y coordinates and count x² + y² ≤ 2⁶² exactly. A scalar Go test checks the complete example stream. At commit, GRID checks integer count bounds and the exact relation between hits and estimated π. Replaying millions of samples while holding transaction locks would make controller cost proportional to simulation length. A dishonest worker can still invent consistent counts. This system assumes trusted private workers.

Retries start the entire calculation from the same approved input. The existing [lease and result fence](0020-execution-consistency.md) protects accepted receipts. Assignment loss can cause repeated computation. Changing the approved worker or operation requires a new approval and submission. No automatic decomposition or cross-worker migration is provided.
