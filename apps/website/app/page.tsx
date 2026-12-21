import Link from "next/link";
import {
  BookOpen,
  ArrowRight,
  Network,
  ShieldCheck,
  RotateCcw,
} from "lucide-react";
import { Cluster } from "./cluster";
import { mode, version } from "./info";
const features = [
  [
    ShieldCheck,
    "Private by design",
    "Keep data on your own network. Each worker owner controls what runs.",
  ],
  [
    Network,
    "Adaptive scheduling",
    "GRID matches tasks to available CPU, memory and runtime capabilities.",
  ],
  [
    RotateCcw,
    "Fault recovery",
    "Retry interrupted partitions and resume from supported checkpoints.",
  ],
] as const;
export default function Home() {
  return (
    <div className="home">
      <div className="wrap hero">
        <div className="intro">
          <Link prefetch={false} href="/release-notes/" className="badge">
            <span />
            Technical Preview <i />
            {version}
          </Link>
          <h1>
            Turn your PCs into
            <br />a compute cluster.
          </h1>
          <p>
            GRID distributes workloads across the computers you already own. Run
            datasets, media processing and approved task graphs on your private
            network.
          </p>
          <div className="buttons">
            <Link prefetch={false} className="btn primary" href="/downloads/">
              <svg
                width="17"
                height="17"
                viewBox="0 0 18 18"
                fill="currentColor"
                aria-hidden="true"
              >
                <path d="M0 0h8.4v8.4H0zm9.6 0H18v8.4H9.6zM0 9.6h8.4V18H0zm9.6 0H18V18H9.6z" />
              </svg>
              {mode === "pending"
                ? "Windows release details"
                : "Download for Windows"}
            </Link>
            <Link prefetch={false} className="btn" href="/getting-started/">
              <BookOpen size={18} />
              Getting started
            </Link>
          </div>
        </div>
        <Cluster />
      </div>
      <section aria-label="Features" className="features">
        <div className="wrap">
          {features.map(([Icon, name, copy]) => (
            <div className="feature" key={name}>
              <Icon size={25} strokeWidth={1.65} />
              <div>
                <h2>{name}</h2>
                <p>{copy}</p>
              </div>
            </div>
          ))}
        </div>
      </section>
      <section className="wrap process">
        <div>
          <h2>Start with one PC</h2>
          <p>
            Try a CSV filter with the included sample. You can run both
            applications on the same Windows computer.
          </p>
          <Link prefetch={false} className="textlink" href="/getting-started/">
            Follow the setup guide <ArrowRight size={16} />
          </Link>
        </div>
        <ol>
          {[
            [
              "Install the controller",
              "Create a local profile and open your dashboard.",
            ],
            [
              "Install workers",
              "Pair each PC and choose how much CPU and RAM to share.",
            ],
            [
              "Submit a workload",
              "Choose a dataset operation and verify the result.",
            ],
          ].map(([title, text]) => (
            <li key={title}>
              <div>
                <h3>{title}</h3>
                <p>{text}</p>
              </div>
            </li>
          ))}
        </ol>
      </section>
    </div>
  );
}
