import Link from "next/link";
import {
  ArrowUpRight,
  Download,
  FileArchive,
  FileText,
  Monitor,
  Server,
} from "lucide-react";
import { asset, mode, previousRelease, repo, tag, version } from "./info";
import { Checksum } from "./copy";
const products = [
  [
    "Controller",
    Server,
    "Install once to manage your cluster, invite workers and open the dashboard.",
  ],
  [
    "Worker",
    Monitor,
    "Install on every participating PC, including the controller PC if it will run tasks.",
  ],
] as const;
const extras = [
  [
    "Examples.zip",
    "Example workloads",
    "16 project ZIPs, synthetic datasets and reference files",
  ],
  ["Guide.zip", "Offline guide", "Setup, troubleshooting, backup and removal"],
  [
    "Notices.zip",
    "Third-party notices",
    "Component inventory and license texts",
  ],
  ["SHA256SUMS", "SHA256SUMS.txt", "Checksums for all seven release files"],
] as const;
export function Downloads({ compact = false }: { compact?: boolean }) {
  return (
    <div className="downloads">
      <div className="releaseLine">
        <span className="eyebrow">Technical Preview · {version}</span>
        <a href={mode === "github" ? tag : repo + "/releases/"}>
          GitHub Releases <ArrowUpRight size={16} />
        </a>
      </div>
      {mode !== "github" && (
        <p className="notice">
          {mode === "local"
            ? "This preview serves locally verified release files."
            : "Public downloads are pending verification in this build. Check GitHub Releases for published installers."}
        </p>
      )}
      {!compact && (
        <p>
          <a href={previousRelease}>
            Find the published v0.2.5 release on GitHub
          </a>
        </p>
      )}
      {!compact && <h2 className="sr-only">Windows installers</h2>}
      <div className="installers">
        {products.map(([name, Icon, copy]) => {
          const file = asset(name);
          return (
            <section key={name}>
              <h3>
                <Icon />
                {name}
              </h3>
              <p>{copy}</p>
              {file.href ? (
                <a
                  className="btn primary"
                  href={file.href}
                  download={file.name}
                >
                  <Download size={17} />
                  Download {name}
                </a>
              ) : (
                <strong>Downloads disabled in this build</strong>
              )}
              <small>
                Windows x64 · {(file.bytes / 1048576).toFixed(1)} MiB · Unsigned
              </small>
              <Checksum hash={file.sha256} label={name} />
            </section>
          );
        })}
      </div>
      {compact ? (
        <p>
          Use Windows x64 with Docker Desktop running Linux containers. Verify
          each SHA-256, install the controller first, then pair a worker.{" "}
          <Link href="/downloads/" prefetch={false}>
            All requirements and files
          </Link>{" "}
          ·{" "}
          <Link href="/getting-started/" prefetch={false}>
            Installation guide
          </Link>
        </p>
      ) : (
        <>
          <h2>Examples and release files</h2>
          {extras.map(([id, title, description]) => {
            const file = asset(id);
            const Icon = id.endsWith(".zip") ? FileArchive : FileText;
            const inner = (
              <>
                <Icon size={21} />
                <div>
                  {title}
                  <small>{description}</small>
                </div>
                {file.href && <Download size={17} />}
              </>
            );
            return file.href ? (
              <a
                key={id}
                className="resource"
                href={file.href}
                download={file.name}
              >
                {inner}
              </a>
            ) : (
              <div className="resource" key={id}>
                {inner}
              </div>
            );
          })}
          <h2>System requirements</h2>
          <ul>
            <li>
              Windows x64 and Docker Desktop on every PC, with virtualization,
              Linux containers and Compose v2. WSL 2 setup may require
              administrator approval and a restart.
            </li>
            <li>
              .NET Framework 4.8 and a modern browser on the controller.
              Microsoft Edge WebView2 on workers.
            </li>
            <li>
              Space for service images, datasets, caches, results and backups.
              Initial setup may require internet access. Review Docker’s
              licensing terms for your use.
            </li>
          </ul>
          <h2>Verify and install</h2>
          <p>
            Compare the complete SHA-256 of each file with a trusted copy of the
            manifest. In the download folder, run this PowerShell command.
          </p>
          <pre>Get-FileHash -Algorithm SHA256 .\\GRID*.exe</pre>
          <p>
            Stop if a hash differs. The installers are unsigned. Follow Windows
            security policy. Use a fresh test account with separate Docker data
            if you used a private build.
          </p>
          <p>
            Run the controller installer first, then the worker installer.
            Follow the{" "}
            <Link prefetch={false} href="/getting-started/">
              three-step setup guide
            </Link>{" "}
            to create your profile and pair a worker. Read the{" "}
            <Link prefetch={false} href="/release-notes/">
              release notes
            </Link>{" "}
            before upgrading.
          </p>
        </>
      )}
    </div>
  );
}
