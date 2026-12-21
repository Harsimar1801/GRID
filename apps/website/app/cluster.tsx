"use client";
import { useState, useSyncExternalStore } from "react";
import { ChevronLeft, ChevronRight, Pause, Play } from "lucide-react";
import { Computer, Hardware } from "./machines";

const sequence = [
  [
    "Distribution",
    "The controller assigns one dataset partition to each worker.",
    [0, 0, 0, 0],
  ],
  [
    "Execution",
    "Four workers process their partitions at different speeds.",
    [56, 74, 38, 62],
  ],
  [
    "Checkpoint",
    "Worker 01 saves a checkpoint after 60% of its partition.",
    [60, 92, 49, 81],
  ],
  [
    "Disconnect",
    "Worker 01 disconnects. Its last saved checkpoint is still available.",
    [-1, 100, 70, 95],
  ],
  [
    "Failover",
    "Once the old lease expires, Worker 02 resumes the first partition from 60%.",
    [-1, 60, 89, 100],
  ],
  [
    "Complete",
    "The controller verifies all four results and combines them in partition order.",
    [-1, 100, 100, 100],
  ],
] as const;

const desktop = {
  box: "0 0 1160 332",
  center: [580, 143],
  workers: [
    [111, 212],
    [315, 138],
    [842, 129],
    [1047, 212],
  ],
  wires: [
    "M580 176 371 272H280L136 206",
    "M580 166 439 101 345 144",
    "M580 166 721 101 811 143",
    "M580 176 789 272H880L1024 206",
  ],
};
const compact = {
  box: "0 0 580 548",
  center: [290, 235],
  workers: [
    [121, 418],
    [118, 137],
    [452, 126],
    [456, 418],
  ],
  wires: [
    "M290 270 221 302 153 390",
    "M290 270V190L153 126",
    "M290 190 431 124",
    "M290 270 359 302 427 390",
  ],
};
const small = "(max-width: 680px)";
function listen(refresh: () => void) {
  const query = window.matchMedia(small);
  query.addEventListener("change", refresh);
  return () => query.removeEventListener("change", refresh);
}
const kinds = ["notebook", "monitor", "tower", "notebook"];

export function Cluster() {
  const mobile = useSyncExternalStore(
    listen,
    () => window.matchMedia(small).matches,
    () => false,
  );
  const [index, select] = useState(1);
  const [paused, pause] = useState(false);
  const [title, description, progress] = sequence[index];
  const { box, center, workers, wires } = mobile ? compact : desktop;
  const [cx, cy] = center;
  function advance(delta: number) {
    select((index + delta + sequence.length) % sequence.length);
  }
  return (
    <div className={"simulation" + (paused ? " paused" : "")}>
      <svg
        className="cluster"
        viewBox={box}
        role="img"
        aria-label={
          "Illustrative simulation. GRID controller and four workers. " +
          progress
            .map(
              (p, i) =>
                "Worker 0" + (i + 1) + (p < 0 ? " offline" : ", " + p + "%"),
            )
            .join(". ")
        }
      >
        <g
          stroke="#171717"
          strokeWidth="1.7"
          strokeLinejoin="round"
          strokeLinecap="round"
        >
          <Hardware />
          {wires.map((d, i) => {
            const offline = progress[i] < 0;
            return (
              <g key={i} stroke={offline ? "#989892" : "#2457c5"} fill="none">
                <path d={d} strokeDasharray={offline ? "5 6" : undefined} />
                {!offline && progress[i] < 100 && (
                  <path
                    className="signal"
                    pathLength="100"
                    d={d}
                    strokeWidth="7"
                    strokeDasharray="2 98"
                    strokeDashoffset={-33 - i * 8}
                    style={{ animationDelay: -i * 1.65 + "s" }}
                  />
                )}
              </g>
            );
          })}
          {workers.map(([x, y], i) => (
            <g key={i} transform={"translate(" + x + " " + y + ")"}>
              <Computer
                kind={kinds[i]}
                progress={progress[i]}
                reverse={i === 3}
              />
              <g
                stroke="none"
                textAnchor="middle"
                transform={"translate(0 " + (i === 1 ? 106 : 92) + ")"}
              >
                <text className="machine-label">
                  Worker 0{i + 1}
                  <tspan
                    x={mobile ? 0 : undefined}
                    dx={mobile ? 0 : 9}
                    dy={mobile ? 25 : 0}
                    className="machine-state"
                  >
                    {progress[i] < 0
                      ? "Offline"
                      : index === 2 && i === 0
                        ? "Saved"
                        : index === 4 && i === 1
                          ? "Restored"
                          : progress[i] + "%"}
                  </tspan>
                </text>
              </g>
            </g>
          ))}
          <use x={cx} y={cy} href="#controller" />
          <text
            x={cx}
            y={cy + 125}
            className="machine-label"
            stroke="none"
            textAnchor="middle"
          >
            GRID Controller
          </text>
        </g>
      </svg>
      <div className="simline">
        <span>Illustrative simulation</span>
        <button
          className="motion"
          aria-label={
            paused ? "Play network animation" : "Pause network animation"
          }
          onClick={() => pause(!paused)}
        >
          {paused ? <Play size={14} /> : <Pause size={14} />}
        </button>
        <div className="stepper">
          <button
            onClick={() => advance(-1)}
            aria-label="Previous simulation step"
          >
            <ChevronLeft size={18} />
          </button>
          <strong>{title}</strong>
          <button onClick={() => advance(1)} aria-label="Next simulation step">
            <ChevronRight size={18} />
          </button>
        </div>
        <p aria-live="polite">
          <span className="sr-only">{title}. </span>
          {description}
        </p>
      </div>
    </div>
  );
}
