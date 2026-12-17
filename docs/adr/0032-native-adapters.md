# 0032 · Owner-approved C and C++ builds

Accepted for Prototype 2 private testing.

Use distinct C and C++ adapter identifiers with either GCC or Clang. The operator request references an owner-installed invocation by digest. The approval binds the named worker, prepared image and version, package, fixed compiler configuration, stage timeouts and resource limits. The worker verifies the local ZIP before handing it to either stage. Native jobs need no dataset object because their inputs are declared in that ZIP.

Compile and execute in different restricted containers from the same immutable image. Transfer a bounded executable through a private file and verify its SHA-256 before execution inside the second container. Persist stage diagnostics, exits and checksummed artifacts through the existing attempt fencing and result receipt. Cancellation and retry continue to use the existing task lifecycle.

See [native setup and limits](../NATIVE_WORKLOADS.md).
