# 0031 · Owner-approved Python invocations

Accepted for Prototype 2 private testing.

The controller and the named worker must independently configure the same invocation approval. Its digest binds the Python image and version, package, dataset bytes, arguments, resource limits and deadline. The worker uses its own approved ZIP and verifies the leased input. Runtime discovery alone grants no execution rights.

Python jobs use a distinct adapter and a single immutable input span. They share the existing registration, lease, retries, result receipt and ownership checks. The worker requires an already verified offline dependency environment before container launch. The container receives read-only project and data files and a fixed launch policy. Output is returned as bounded data through the existing fenced result report. GRID records completed invocations with their program exit status. Batch checkpoints and arbitrary remote commands are outside this adapter.

General execution stays disabled by default. See [setup and isolation limits](../PYTHON_WORKLOADS.md).
