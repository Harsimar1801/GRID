import Link from "next/link";
import { ArrowRight, Download } from "lucide-react";
import { Cluster } from "./cluster";
import { Downloads } from "./downloads";
import { Screens } from "./screens";

const stages = [
  [
    "Connect",
    "Pair a worker with your controller. Set how much CPU and memory it can share.",
  ],
  [
    "Submit",
    "Choose a dataset operation or an approved project in the dashboard.",
  ],
  [
    "Distribute",
    "GRID assigns independent tasks to available workers and tracks each result.",
  ],
  [
    "Recover",
    "If a worker drops out, GRID can retry unfinished tasks without repeating completed ones.",
  ],
];

function ReadMore({ href, children }: { href: string; children: string }) {
  return (
    <Link href={href} className="textlink" prefetch={false}>
      {children} <ArrowRight size={18} />
    </Link>
  );
}

function Graph() {
  return (
    <svg
      className="diagram"
      role="img"
      aria-label="A dataset splits into three partitions. Each runs on an eligible worker before the results are merged."
      viewBox="0 0 500 280"
    >
      <g fill="none" stroke="#2457c5" strokeWidth="2">
        <path d="M70 140H425M115 140Q135 140 135 120V65Q135 45 155 45H345Q365 45 365 65V120Q365 140 385 140M115 140Q135 140 135 160V215Q135 235 155 235H345Q365 235 365 215V160Q365 140 385 140" />
      </g>
      {[45, 140, 235].map((y, i) => (
        <g key={y} transform={"translate(185 " + y + ")"}>
          <rect x="4" y="-26" width="130" height="59" rx="4" />
          <rect
            y="-30"
            width="130"
            height="59"
            rx="4"
            fill="white"
            stroke="#171717"
            strokeWidth="1.6"
          />
          <text x="65" y="-5">
            Worker 0{i + 1}
          </text>
          <path d="M21 11h88" stroke="#e5e7eb" strokeWidth="6" />
          <path
            d={"M21 11h" + [66, 34, 77][i]}
            stroke="#2457c5"
            strokeWidth="6"
          />
        </g>
      ))}
      {[60, 440].map((x, i) => (
        <g key={x} transform={"translate(" + x + " 140)"}>
          <path
            d="M-28-36H9L28-17V36H-28ZM9-36v19h19"
            fill="white"
            stroke="#171717"
            strokeWidth="1.8"
          />
          <path
            d="M-17-6H17M-17 5H17M-17 16H8"
            stroke="#2457c5"
            strokeWidth="3"
          />
          <text y="65">{i === 0 ? "Dataset" : "Result"}</text>
        </g>
      ))}
    </svg>
  );
}

function Recovery() {
  return (
    <svg
      className="diagram"
      role="img"
      aria-label="Worker 02 picks up the unfinished partition at the last saved batch after Worker 01 disconnects."
      viewBox="0 0 500 260"
    >
      <path d="M30 75H470M30 192H470" stroke="#e2e3df" strokeWidth="24" />
      <path d="M30 75H260" stroke="#171717" strokeWidth="24" />
      <path
        d="M260 75H312"
        stroke="#949692"
        strokeDasharray="2 4"
        strokeWidth="24"
      />
      <path d="M260 192H470" stroke="#2457c5" strokeWidth="24" />
      <g stroke="#2457c5" fill="none" strokeWidth="2">
        <path d="M260 52V174m-8-10 8 10 8-10" />
        <circle cx="260" cy="75" r="8" fill="white" />
        <path d="M332 69l12 12m0-12-12 12" stroke="#171717" />
      </g>
      <text x="78" y="43">
        Worker 01
      </text>
      <text x="78" y="161">
        Worker 02
      </text>
      <text x="260" y="37" fill="#2457c5">
        Checkpoint
      </text>
      <text x="404" y="113">
        Disconnect
      </text>
      <text x="365" y="237" fill="#2457c5">
        Resumed work
      </text>
    </svg>
  );
}

export default function Home() {
  return (
    <>
      <div className="wrap hero">
        <h1>
          Your computers. <br />
          One compute network<span>.</span>
        </h1>
        <p>
          GRID connects your computers into a distributed execution network that
          schedules workloads, shares computational resources and recovers
          interrupted tasks.
        </p>
        <div className="buttons">
          <Link prefetch={false} className="btn" href="/downloads/">
            <Download size={18} />
            Download GRID
          </Link>
          <ReadMore href="/architecture/">Explore the architecture</ReadMore>
        </div>
        <Cluster />
      </div>
      <section className="paper block" id="how-it-works">
        <div className="wrap">
          <div className="section-title">
            <h2>How GRID works</h2>
            <ReadMore href="/getting-started/">
              Set up your first worker
            </ReadMore>
          </div>
          <ol className="steps">
            {stages.map(([name, copy], i) => (
              <li key={name}>
                <span className="eyebrow">0{i + 1}</span>
                <h3>{name}</h3>
                <p>{copy}</p>
              </li>
            ))}
          </ol>
        </div>
      </section>
      <div className="wrap stories block">
        <section className="story">
          <div>
            <span className="eyebrow">Distributed execution</span>
            <h2>Split the work where it makes sense.</h2>
            <p>
              Filter a CSV in parallel or define independent steps in an
              approved project. GRID waits for each step’s inputs before
              assigning it to a worker.
            </p>
            <h3>Adaptive scheduling</h3>
            <p>
              The scheduler checks CPU, memory and runtime compatibility. For
              supported jobs, it can keep the work on one computer when sending
              data would take longer.
            </p>
            <ReadMore href="/workloads/">See supported workloads</ReadMore>
          </div>
          <Graph />
        </section>
        <section className="story">
          <div>
            <span className="eyebrow">Checkpoint recovery</span>
            <h2>Pick up at the last saved batch.</h2>
            <p>
              When a laptop goes offline, another eligible worker can resume a
              supported partition from its last valid checkpoint. Other tasks
              follow their retry policy.
            </p>
            <h3>Private networking</h3>
            <p>
              Workers connect over your LAN or an optional private Tailscale
              network. Each owner decides when to share resources and which
              runtimes to allow.
            </p>
            <ReadMore href="/security/">Review security and privacy</ReadMore>
          </div>
          <Recovery />
        </section>
      </div>
      <section className="paper block">
        <div className="wrap console">
          <h2>Inside the GRID dashboard</h2>
          <p>
            Two views from local tests. Review the limits on a workload, then
            compare completed runs.
          </p>
          <Screens />
        </div>
      </section>
      <section className="wrap block performance">
        <div>
          <span className="eyebrow">Engineering and performance</span>
          <h2>When one worker is faster.</h2>
          <p>
            In a small matrix multiplication test, splitting the job into four
            blocks and joining the results took longer than running it whole.
          </p>
          <ReadMore href="/limitations/">
            Understand the preview limits
          </ReadMore>
        </div>
        <figure>
          <figcaption>Matrix multiplication · elapsed time</figcaption>
          <div>
            One whole task <strong>3.289 s</strong>
          </div>
          <div
            className="measure"
            style={{ width: (3.289 / 6.797) * 100 + "%" }}
          />
          <div>
            Forced distribution <strong>6.797 s</strong>
          </div>
          <div className="measure" />
          <p>
            One run per configuration, with runtime images already cached. Two
            local agents with simulated hardware profiles shared one Windows PC
            running Docker Linux containers on an Intel Core i5-12450HX.
            Physical cluster testing is pending.
          </p>
        </figure>
      </section>
      <section className="paper block">
        <div className="wrap">
          <h2>Download GRID</h2>
          <Downloads compact />
        </div>
      </section>
    </>
  );
}
