# 0030 · Project package storage and offline dependencies

Accepted for Prototype 2 development.

Store ZIPs by the SHA-256 of their exact contents under a separate object prefix exposed through the existing authenticated operator API. Validate ZIP metadata, portability, declarations and decompressed lengths and checksums without extracting files. Use the same validator on the worker and verify the package digest before trusting its manifest. Directory packaging is a local CLI operation using the same ZIP format. PostgreSQL continues to own execution state. Package intake does not create a job.

The first dependency preparation policy uses immutable, owner-approved Python images with preinstalled dependencies. The owner explicitly approves both the package and prepared image. A fixed isolated checker reads the version lock and inspects distribution metadata. The image is the reusable dependency environment. Cache the verification of the most recent lock locally. Preparation never mounts submitted files, runs an installer or grants permission to execute applications.

See [commands and limitations](../PROJECT_PACKAGING.md) and [workload isolation](0029-workload-isolation.md).
