# 0044 · Unambiguous runtime policy and result metadata

Accepted for private Prototype 2 tests on 2026-12-16.

GRID must derive one interpretation of a permission, replay decision, image selection or stage outcome. A digest binds bytes, but two decoders can give those bytes different meanings.

- Reject duplicate control fields, including case aliases, before decoding submissions, approvals, runtime profiles, desktop commands and structured program receipts. Preserve arbitrary data keys in the Prototype 1 dataset operation payload. Maintain existing size bounds and typed validators. Preserve the desktop sender's `runtime_cache_mib` wire name.
- Treat dependency archives as data. Check the length and checksum of each JAR member under the existing per-JAR expansion ceiling. Keep extraction confined to the approved runtime.
- Check locally installed profile pins and approved package type before launch. Complete Python dependency and runtime checks before requesting input. Keep the cache lock from those checks through execution and cleanup. This may delay a concurrent owner operation during input transfer.
- Reconcile only the reserved container names for the selected receipt under that lock before owner preparation reuses it or cleanup retires it. Failed reconciliation invalidates readiness. Never remove unrelated containers, prune owner images or auto-install a replacement.
- Derive public program report metadata from typed results. Publish captured output only through its dedicated filtered log entries. Keep existing numerical and media report formats and immutable receipts. Existing published artifacts are immutable and require separate review.

No new listener, principal, permission, workload category or retry right. Existing [execution fencing](0020-execution-consistency.md), [artifact publication](0039-workload-artifacts.md) and [replay policy](0040-runtime-recovery.md) continue to apply. See the [audit](../PROTOTYPE_2_SECURITY_AUDIT.md) for residual risks and tests.
