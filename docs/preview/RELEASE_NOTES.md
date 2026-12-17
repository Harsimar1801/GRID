# GRID v0.2.0 Technical Preview

GRID shares CPU work across computers whose owners choose to participate. This Windows x64 preview is for evaluation on a single computer or a trusted private network with non-sensitive data. Start with the included CSV example.

## What you can try

- Install the controller, create a local identity, prepare Docker services and launch the web console.
- Pair a worker using a temporary invitation. Choose resource limits, start sharing explicitly and stop from the worker window or tray.
- Run predefined CSV, JSON Lines, text and image operations. Monitor assignments, retries and results. Download the final output and verify it against the example.
- Experiment with individually approved Python, C, C++, Java, offline build, FFmpeg and scientific workloads. These require separately provisioned, reviewed runtime images. A project ZIP alone grants no execution rights.

## Downloads

Use the **Technical Preview** installers and the matching **SHA256SUMS.txt** from this release. The installers are unsigned. Check the hashes against a trusted copy of the manifest. Download the guide, examples and third-party notices alongside them. Start with **QUICK_START.md**. The guide ZIP includes installation, workload instructions, architecture, security and privacy, troubleshooting and removal.

For a first run, install both applications on the same PC. Windows x64, .NET Framework 4.8, WebView2 and Docker Desktop with Linux containers and Compose v2 are required. Initial setup may need internet access. The applications include their frontends and GRID executables.

## Compatibility and limitations

- This public preview uses version 0.2.0. Earlier private builds include a different worker with the same version and builds numbered 0.2.1 through 0.2.3. Use a fresh Windows test account and an isolated Docker environment. Avoid installing over a private build or attaching this preview to live data.
- Physical multi-laptop testing remains pending. Clean-machine setup, vendor dependency prompts and backup restoration still need verification.
- Container isolation has limitations. Linux containers share a kernel. Use only trusted operators and worker owners, reviewed programs and non-sensitive inputs. Keep management ports local.
- GRID partitions supported datasets. It does not automatically parallelize arbitrary programs or support arbitrary process or memory migration. GPU execution and unrestricted remote shells are disabled.
- Performance improvements are workload-dependent. Small inputs, startup, transfers and result aggregation can make a local run faster. ETA accuracy varies with worker availability and history.
