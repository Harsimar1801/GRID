import Link from "next/link";
import { ArrowRight } from "lucide-react";
import { Cluster } from "./cluster";
import {
  sections,
  pages,
  repo,
  tag,
  mode,
  previousRelease,
  version,
} from "./info";

export function GettingStarted() {
  return (
    <>
      <p className="notice">
        Use non-sensitive sample data on a trusted computer. The installers are
        unsigned. Check the{" "}
        <Link prefetch={false} href="/downloads/">
          requirements and hashes
        </Link>{" "}
        first.
      </p>
      <h2>1. Install the controller</h2>
      <ol>
        <li>
          Start Docker Desktop with Linux containers. Run the GRID Controller
          installer and open the app from Start.
        </li>
        <li>
          Choose <strong>This computer only</strong>, then{" "}
          <strong>Create profile and TLS</strong>. Approve{" "}
          <strong>Prepare services</strong> to get the required images. Select{" "}
          <strong>Start controller</strong> and <strong>Check services</strong>.
        </li>
        <li>
          Choose <strong>Open dashboard</strong>. In the dashboard’s Settings,
          enter the operator token from <strong>Show token</strong> in the
          controller and click <strong>Connect</strong>. Keep this credential
          private.
        </li>
      </ol>
      <h2>2. Install workers</h2>
      <ol>
        <li>
          Run the GRID Worker installer. Open it from Start, review the system
          checks and approve <strong>Prepare bundled runtime</strong>.
        </li>
        <li>
          In the controller enter <code>demo-1</code> and click{" "}
          <strong>Invite worker</strong>. On the same PC, enter{" "}
          <code>127.0.0.1:55051</code> in the worker and choose{" "}
          <strong>Test connection</strong>.
        </li>
        <li>
          Enter the one-use invitation code within five minutes. Choose{" "}
          <strong>Pair and enroll</strong>. The worker disconnects after
          enrollment.
        </li>
        <li>
          Set contribution limits. Try one CPU, 512 MiB and one task if
          available. Finish setup and select{" "}
          <strong>Allow datasets &amp; start</strong>. Check that the dashboard
          shows the worker online.
        </li>
      </ol>
      <p>
        For additional PCs, create a separate private LAN profile with the
        correct interface and matching TLS certificate. Pair each consenting
        device with a unique ID and the controller’s private address. Physical
        multi-laptop verification remains pending.
      </p>
      <h2>3. Submit a workload</h2>
      <p>
        Extract the{" "}
        <Link prefetch={false} href="/downloads/">
          example workloads
        </Link>
        . In the dashboard choose{" "}
        <strong>Create workload → Upload → CSV</strong>. Select{" "}
        <code>data/regions.csv</code> and name the dataset <code>regions</code>.
        Choose <strong>Filter records</strong>, field <code>region</code>,
        comparison <strong>Equals</strong> and value <code>west</code>. Click{" "}
        <strong>Submit workload</strong>.
      </p>
      <p>
        Download the completed result and compare it with{" "}
        <code>expected/regions-west.csv</code>. Both should contain these rows
        in order.
      </p>
      <pre>{`id,region,amount
1,west,2
3,west,4`}</pre>
      <p>
        When finished, select <strong>Stop</strong> in the worker and{" "}
        <strong>Stop services</strong> in the controller. For help, see{" "}
        <Link prefetch={false} href="/documentation/#help">
          troubleshooting
        </Link>
        .
      </p>
    </>
  );
}

export function Architecture() {
  return (
    <>
      <figure>
        <Cluster />
        <figcaption>
          Illustrative private network. Each worker establishes its own
          authenticated TLS connection to the controller.
        </figcaption>
      </figure>
      <h2>Control and storage</h2>
      <p>
        The local dashboard submits work to the Go controller. PostgreSQL holds
        job state, task leases and accepted results. Redis speeds up
        notifications. S3-compatible object storage holds large files and
        checkpoints.
      </p>
      <h2>Placement and execution</h2>
      <p>
        The controller splits datasets at record boundaries. The scheduler
        checks consent, health, resources and runtime compatibility before
        comparing eligible workers. Preparation, transfer costs and execution
        history can influence placement.
      </p>
      <p>
        The Go worker receives an assignment over authenticated gRPC and runs a
        restricted Linux container. Approved graphs split work into independent
        tasks. Dependent tasks wait for committed inputs, and a final task
        combines the outputs in a fixed order.
      </p>
      <h2>Result integrity and recovery</h2>
      <p>
        The controller checks the worker session, attempt number and current
        lease before accepting a result. A task may run again after an
        interruption. Only one result is accepted per successful task.
      </p>
      <p>
        Supported operations can resume at a valid batch checkpoint. Other tasks
        follow their retry policy. The controller verifies completeness and
        checksums before combining partition results. See{" "}
        <Link prefetch={false} href="/limitations/">
          recovery limits
        </Link>
        .
      </p>
    </>
  );
}

export function Workloads() {
  return (
    <>
      <h2>Built-in dataset operations</h2>
      <p>
        Use <strong>Create workload</strong> with the bundled worker runtime.
        Text formats require UTF-8. Start with small files. The default per-file
        limit is 64 MiB.
      </p>
      <dl>
        {[
          [
            "CSV",
            "Filter records, select or transform columns, aggregate numbers or groups, and sort globally.",
          ],
          [
            "JSON Lines",
            "Filter, extract top-level fields, transform and validate records.",
          ],
          [
            "Plain text",
            "Count lines, calculate word frequencies and compute basic statistics.",
          ],
          [
            "PNG and JPEG",
            "Resize, compress, convert formats or produce grayscale images.",
          ],
        ].map(([name, text]) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd>{text}</dd>
          </div>
        ))}
      </dl>
      <h2>Experimental runtimes</h2>
      <p>
        These require separate provisioning and approval. In Runtime registry,
        pin a reviewed image ID. The owner prepares the local image, verifies
        its version and approves the exact workload before starting
        participation.
      </p>
      <dl>
        {[
          [
            "Python",
            "Run a reviewed script against an input dataset. Examples include matrix multiplication, text analysis and CSV totals.",
          ],
          [
            "C and C++",
            "Compile with GCC or Clang and optionally execute in a separate restricted stage.",
          ],
          [
            "Java",
            "Compile sources, select a main class, run within a heap limit and retrieve the JAR.",
          ],
          [
            "Software builds",
            "Use offline CMake, Maven, Gradle, Go or Node.js profiles with approved dependencies.",
          ],
          [
            "Video",
            "Use CPU-based FFmpeg for conversion, compression, resizing, audio extraction, frames or thumbnails.",
          ],
          [
            "Scientific computing",
            "Run predefined matrix operations, integration, statistics, linear algebra, seeded simulations and optimization.",
          ],
        ].map(([name, text]) => (
          <div key={name}>
            <dt>{name}</dt>
            <dd>{text}</dd>
          </div>
        ))}
      </dl>
      <h2>Distributed applications</h2>
      <dl>
        <div>
          <dt>Media</dt>
          <dd>
            Process image batches and supported MP4 segments. GRID validates the
            assembled video and can use whole-file processing when a split is
            unsuitable.
          </dd>
        </div>
        <div>
          <dt>Native builds and rendering</dt>
          <dd>
            Compile approved C/C++ translation units in parallel and link once.
            Render bounded Blender frame ranges with an approved optional image.
          </dd>
        </div>
        <div>
          <dt>Scientific computing</dt>
          <dd>
            Run matrix blocks, integration sweeps and seeded Monte Carlo shards.
            Supported simulations can resume from a verified checkpoint.
          </dd>
        </div>
        <div>
          <dt>Custom project graphs</dt>
          <dd>
            Declare tasks and dependencies in an approved Python, Java, C or C++
            project. Each edge carries one declared integer. Workload Studio
            shows node progress and the final aggregate.
          </dd>
        </div>
      </dl>
      <h2>Try an example</h2>
      <p>
        Extract the outer{" "}
        <Link prefetch={false} href="/downloads/">
          examples ZIP
        </Link>
        . For projects, upload one intact inner ZIP containing{" "}
        <code>grid.json</code> in Workload Studio. Verify its SHA-256 and review
        source, inputs, CPU, RAM and timeout before granting approval. Video and
        scientific operations take typed inputs directly.
      </p>
    </>
  );
}

export function Documentation() {
  return (
    <>
      <div className="directory">
        {sections
          .filter((s) => s !== "documentation")
          .map((s) => (
            <Link
              prefetch={false}
              className="resource"
              key={s}
              href={"/" + s + "/"}
            >
              <div>
                {pages[s][0]}
                <small>{pages[s][1]}</small>
              </div>
              <ArrowRight size={18} />
            </Link>
          ))}
      </div>
      <h2 id="help">Troubleshooting</h2>
      {[
        [
          "The worker won’t open",
          "Check Microsoft Edge WebView2 and look for an existing GRID Worker in the system tray. Confirm Docker Desktop is running Linux containers.",
        ],
        [
          "Pairing fails",
          "Verify both clocks, the controller address and the certificate address. Request a fresh invitation after expiry. Check Wi-Fi peer isolation and private firewall rules with the network owner.",
        ],
        [
          "The worker disconnected after pairing",
          "Pairing finishes with participation off. Review limits and start sharing explicitly.",
        ],
        [
          "A task stays queued",
          "Check worker health, battery rules, available memory and approved runtime version. An earlier lease may need to expire before reassignment.",
        ],
        [
          "Studio rejected my ZIP",
          "Upload one inner project ZIP under 16 MiB. Verify the root grid.json, entry point, file types and exact package approval.",
        ],
        [
          "My CSV contains only headers",
          "Check column spelling, case and the comparison value. Compare the provided sample against its expected output.",
        ],
      ].map(([q, a]) => (
        <details key={q}>
          <summary>{q}</summary>
          <p>{a}</p>
        </details>
      ))}
      <h2>Backup and removal</h2>
      <p>
        Finish work, stop workers and stop controller services. Keep the
        complete private profile, stopped PostgreSQL and object volumes, and
        matching installer together in an encrypted backup. Rehearse restoration
        on an isolated host.
      </p>
      <p>
        Revoke retired workers, disable sign-in startup and exit the tray. Use
        Windows Settings → Apps → Installed apps to remove each application.
        Controller data and Docker volumes remain. See the{" "}
        <Link prefetch={false} href="/downloads/">
          offline guide
        </Link>{" "}
        for retention and restore instructions.
      </p>
    </>
  );
}

export function Release() {
  return (
    <>
      <h2>{version} Technical Preview</h2>
      <p>
        {mode === "github"
          ? "Windows x64 preview."
          : "Prepared for release review. GitHub publication is pending."}{" "}
        <a href={mode === "github" ? tag : repo + "/releases/"}>
          GitHub Releases
        </a>
      </p>
      <ul>
        <li>
          Windows controller and worker installers with optional private
          Tailscale pairing. The tailnet administrator approves devices and the
          worker owner chooses when to share resources.
        </li>
        <li>
          Dataset processing and approved runtimes use latency-aware scheduling.
          Supported transfers can resume while the original authorization is
          valid.
        </li>
        <li>
          Approved graphs for media, native compilation, Blender frame ranges,
          fixed scientific operations and custom projects. The example archive
          includes 16 project packages.
        </li>
      </ul>
      <h2>Local verification</h2>
      <p>
        Same-host workers and real containers verified distributed workloads,
        checksummed outputs, checkpoint restoration and controller restart.
        Private overlay authorization used local test fixtures. Physical LAN and
        WAN verification remain pending.
      </p>
      <p>
        <a href={previousRelease}>View the published v0.2.5 release</a>
      </p>
      <h2>Before installing</h2>
      <p>
        Both installers are unsigned. Use a fresh test account and isolated
        Docker data. Back up the controller profile and data before an upgrade.
        Read the{" "}
        <Link prefetch={false} href="/limitations/">
          known limitations
        </Link>{" "}
        and verify the{" "}
        <Link prefetch={false} href="/downloads/">
          release files
        </Link>
        .
      </p>
    </>
  );
}

export function Security() {
  return (
    <>
      <p className="notice">
        Use reviewed code and non-sensitive data on trusted private computers.
        Container isolation has limitations.
      </p>
      <h2>Keep management local</h2>
      <p>
        This static website has no connection to your cluster. Use the installed
        dashboard on the controller PC. Keep the operator token private. Never
        paste it into a public website. Avoid internet-facing ports and public
        access to management services.
      </p>
      <p>
        Verify the private controller address independently. Each one-time
        invitation pairs one worker. Registration uses TLS. Revoke lost devices
        and replace exposed credentials.
      </p>
      <h2>Private overlay access</h2>
      <p>
        Install Tailscale separately and have the tailnet administrator approve
        both devices. Limit access to the worker connection and temporary
        pairing ports. The controller and worker check the selected overlay
        address and verify GRID TLS. Use local or LAN mode when Tailscale is
        unavailable.
      </p>
      <h2>Worker consent</h2>
      <p>
        Participation starts disabled. The owner sets resource limits and can
        stop sharing. Optional runtimes require a reviewed image and separate
        workload approval. An approval can permit repeat runs until revoked.
        Stop participation and revoke grants when retiring a worker.
      </p>
      <h2>Data and retention</h2>
      <p>
        The controller stores private keys, credentials, project files,
        datasets, logs, checkpoints, outputs and worker telemetry. Workers
        receive assigned inputs and can retain enrollment keys, local history
        and caches. Backups and Docker data can survive uninstallation.
      </p>
      <p>
        Programs may write input data into logs or outputs. Redaction is best
        effort. Keep secrets out of arguments, filenames, source and datasets.
        Treat downloaded artifacts as untrusted.
      </p>
      <h2>External services</h2>
      <p>
        The site uses local fonts and includes no analytics scripts. The hosting
        provider can receive ordinary request metadata such as IP addresses.
        Following GitHub links or downloading dependencies can send requests to
        external services. Review provider terms before use.
      </p>
    </>
  );
}

export function Limitations() {
  return (
    <>
      <h2>Verification scope</h2>
      <p>
        Physical multi-laptop and Tailscale WAN testing remain pending.
        Clean-machine installation, prerequisite prompts and restoration from
        exported backups also need verification. The installer tests ran on a
        single Windows development PC.
      </p>
      <h2>Isolation and compatibility</h2>
      <p>
        Containers share a kernel. Docker and the local account are trusted. Do
        not run hostile programs or expose GRID to the public internet. Windows
        x64 installers are unsigned. Use CPU runtimes for the preview. Optional
        CUDA modes still need device verification.
      </p>
      <h2>Parallelism and performance</h2>
      <p>
        GRID partitions supported datasets. Arbitrary programs are not
        automatically parallelized. Supported video modes can distribute
        eligible MP4 inputs. Performance improvements are workload-dependent.
        Transfer, startup and aggregation costs can make single-machine
        execution faster.
      </p>
      <h2>Recovery boundaries</h2>
      <p>
        Arbitrary process migration is unsupported. Application checkpoints
        cover specific operations. Other work can restart only as permitted by
        its retry policy. A retry may repeat execution. There is one controller
        and no automatic controller failover.
      </p>
      <p>
        Use the{" "}
        <Link prefetch={false} href="/getting-started/">
          single-PC walkthrough
        </Link>{" "}
        to evaluate the preview before adding computers.
      </p>
    </>
  );
}
