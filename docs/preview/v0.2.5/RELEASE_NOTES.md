# GRID v0.2.5 Technical Preview

GRID pools CPU time from consenting computers. This unsigned Windows x64 preview is for evaluation with reviewed workloads and non-sensitive data. Start with the included CSV on one PC, then try a trusted LAN or an approved private Tailscale network.

## What's new

- Optional Tailscale IPv4 selection in the controller and worker setup flows. A private invitation pairs one approved device. Worker execution still requires a separate consent step.
- Scheduling and ETA account for the observed acknowledgement time of a worker connection.
- Supported worker inputs, ZIP downloads and video uploads can resume after a brief interruption while their original authorization is valid. Managed artifacts support verified range downloads.
- The controller dashboard, API and bundled data services stay on the controller PC.

## Compatibility and evidence

Prototype 1 dataset processing and Prototype 2 reviewed runtimes are available through their existing local and private-LAN workflows. Runtime images require separate provisioning and per-invocation approval. Use the included examples and compare results to their references.

The verification program uses isolated Windows installs, local Docker, delayed RPC acknowledgements and loopback TCP interruptions. **Physical multi-computer and WAN verification remain pending.** Use the [private overlay guide](PRIVATE_OVERLAY.md) for a controlled trial. Resume can require retransmission after process loss or an expired lease. Recovery still depends on an available checkpoint or the permitted retry budget.

## Installation and limits

Use the matching controller, worker and SHA256SUMS.txt from this release. Both installers are unsigned. Read the [installation guide](INSTALLATION.md) before reusing a controller profile or data directory. Keep backups and keep the previous release together with its pre-upgrade data.

Use trusted operators and consenting worker owners. Containers share a kernel. Use reviewed programs and keep GRID services off public networks. GRID splits supported datasets into partitions. General-purpose jobs run as complete invocations. Automatic decomposition of arbitrary software, arbitrary process migration, GPU execution and remote shells remain outside this release.
