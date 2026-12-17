# Third-party notices

The accompanying notices archive contains the dependency inventory and upstream license texts collected from the build inputs. The inventory includes build-time and transitive components. Some apply only to particular targets. Keep these notices with redistributed copies. Attribution names and public project contacts belong to their respective upstream notices.

| Component | Role | Source or terms |
| --- | --- | --- |
| Go and Go modules | Controller, worker, certificate issuer and dataset processor | [Go](https://go.dev/LICENSE), module notices in the archive |
| Rust and Tauri | Native worker shell | [Rust](https://www.rust-lang.org/policies/licenses), [Tauri](https://github.com/tauri-apps/tauri), crate inventory and licenses |
| React, React DOM, Next.js and related packages | Browser and desktop interfaces | [React](https://github.com/facebook/react), [Next.js](https://github.com/vercel/next.js), package notices |
| Lucide and Geist | Icons and fonts | [Lucide](https://lucide.dev/license), [Geist](https://github.com/vercel/geist-font), bundled ISC and SIL Open Font License texts |
| NSIS and Tauri installer helpers | Windows setup | [NSIS](https://nsis.sourceforge.io/License), [Tauri tooling](https://github.com/tauri-apps/tauri) |
| Microsoft WebView2Loader | WebView2 integration | Microsoft WebView2 SDK 1.0.3800.47 terms and notices in the archive |

The source of each listed Rust crate is available at the version-specific crates.io URL in the inventory. MPL-covered dependencies are used unmodified. Their source and licenses remain available from the corresponding upstream package.

## Separately provisioned software

Windows, .NET Framework, WebView2 Runtime, WSL and [Docker Desktop](https://www.docker.com/legal/docker-subscription-service-agreement/) are subject to their vendors' terms. Check licensing for your environment. Docker Desktop eligibility depends on usage.

After approval the controller uses [PostgreSQL](https://www.postgresql.org/about/licence/), [Redis](https://redis.io/legal/licenses/) and [SeaweedFS](https://github.com/seaweedfs/seaweedfs) images. Docker images include their own operating-system packages. Optional runtimes such as Python, OpenJDK, GCC, LLVM, Maven, Gradle, Node.js, FFmpeg, NumPy and SciPy are supplied separately. Review licenses and image provenance for each environment, including enabled media codecs, before provisioning or redistributing images.
