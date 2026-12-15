# 0003 · Local infrastructure and operator surfaces

Accepted for Prototype 1 on 2026-12-14.

Run PostgreSQL, Redis and a single-node SeaweedFS S3 service in Compose with loopback ports. The development environment could not pull the requested MinIO server image from its registries. SeaweedFS works with the MinIO Go SDK using path-style S3 requests and the us-east-1 region. The server is interchangeable for the tested bucket and object operations. Test any replacement before relying on other S3 features.

Run the Go binaries on the host to keep worker consent visible. Keep a read-only Next.js static export shared by the web client and Tauri. A loopback HTTP projection exposes only recent job IDs, states and aggregate counts. No controller token is embedded in JavaScript. Local processes can read this projection. Web origins are restricted and the desktop has no worker management privileges.

The development stack has no high availability. The shared bearer credential on plaintext gRPC and the local object account are for isolated development. Use protected tunnels for experiments. Do not expose these ports to untrusted networks.
