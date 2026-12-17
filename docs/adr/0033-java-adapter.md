# 0033 · Owner-approved Java builds

Accepted for Prototype 2 private testing.

Add a Java adapter using an exact, owner-approved JDK image and version. Controller and worker approve the same project ZIP, main class, heap and stage limits. The package declares source files and hashes for each approved dependency JAR. Use an explicit classpath and disable annotation processing. Reject JAR manifests with Class-Path so the launcher cannot expand the configured classpath through dependency metadata.

Compile and validate the main method inside one restricted container, then create a bounded JAR. Verify its checksum before execution in another container. Retain compilation and run logs, exits and artifact digests in the existing fenced task receipt. Java jobs reuse the existing registration and lease lifecycle.

See [Java setup and limits](../JAVA_WORKLOADS.md).
