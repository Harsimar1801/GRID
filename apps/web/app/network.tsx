import { useMemo, useState } from "react";
import {
  ArrowUpRight,
  ChevronLeft,
  ChevronRight,
  Cpu,
  HardDrive,
  Minus,
  Plus,
  Scan,
  Search,
  Server,
  Unplug,
  Pause,
  Play,
  Network,
} from "lucide-react";
import {
  Cluster,
  Worker,
  bytes,
  format,
  ramUsed,
  message,
  request,
  time,
  title,
  enabled,
} from "./api";
import { Badge, Empty, KeyValue, Meter, JobLink, Access } from "./ui";
import { WorkerCapabilities } from "./runtimes";

function Rack({
  main = false,
  online = false,
}: {
  main?: boolean;
  online?: boolean;
}) {
  const base = main ? "core" : "edge";
  return (
    <g filter="url(#shadow)">
      {[28, 14, 0].map((y) => (
        <g key={y} transform={"translate(0 " + y + ")"}>
          <path
            d="M-54 -1L54 -1V7Q54 10 50 12L5 35Q0 38 -5 35L-50 12Q-54 10 -54 7Z"
            fill={"url(#" + base + "Front)"}
            stroke={main ? "#5248e6" : "#acb8d3"}
            strokeWidth=".8"
          />
          <path
            d="M-54 0Q-54 -2 -49 -5L-5 -27Q0 -30 5 -27L49 -5Q58 0 49 5L5 27Q0 30 -5 27L-49 5Q-54 2 -54 0Z"
            fill={"url(#" + base + ")"}
            stroke={main ? "#9796ff" : "#c3cde4"}
            strokeWidth="1.3"
          />
          <path
            d="m-48 6 43 22q5 2 10 0l44-23"
            stroke="#fff"
            fill="none"
            opacity=".6"
          />
          <path
            d="M-36 15l12 6"
            stroke={main ? "#c8caff" : "#8896ba"}
            strokeWidth="2"
            strokeLinecap="round"
          />
          {[32, 38, 44].map((x, i) => (
            <circle
              key={x}
              cx={x}
              cy={18 - i * 3}
              r="1.45"
              fill={
                online && i === 2 ? "#05d594" : main ? "#c9dfff" : "#929fc1"
              }
            />
          ))}
        </g>
      ))}
      {main ? (
        <g transform="matrix(1 .5 -1 .5 0 0)" fill="white">
          {[-1, 0, 1].flatMap((i) =>
            [-1, 0, 1].map((j) => (
              <rect
                key={i + ":" + j}
                x={i * 10 - 3.8}
                y={j * 10 - 3.8}
                width="7.6"
                height="7.6"
                rx="1"
                opacity={i === 1 && j === -1 ? 0.48 : 1}
              />
            )),
          )}
        </g>
      ) : (
        <path
          d="M-13 -3l18 9m-13-12 18 9m-13-12 18 9"
          stroke="#bac5df"
          strokeWidth="3"
          strokeLinecap="round"
        />
      )}
    </g>
  );
}
const corners = [
  [108, 54],
  [492, 54],
  [108, 176],
  [492, 176],
];
export function MapPanel({
  c,
  full = false,
  select,
  selected,
}: {
  c: Cluster;
  full?: boolean;
  select?: (s: string) => void;
  selected?: string;
}) {
  const [page, show] = useState(0),
    [zoom, scale] = useState(1);
  const workers = c.data?.workers || [],
    pages = Math.max(1, Math.ceil(workers.length / 6)),
    current = Math.min(page, pages - 1);
  const slice = workers.slice(current * 6, current * 6 + 6);
  const schematic = !slice.length;
  const points =
    slice.length > 4
      ? [...corners, [54, 115], [546, 115]]
      : slice.length === 1
        ? [[490, 115]]
        : slice.length === 2
          ? [
              [110, 115],
              [490, 115],
            ]
          : slice.length === 3
            ? [corners[0], corners[2], [490, 115]]
            : corners;
  const go = (worker: string) => {
    if (select) select(worker);
    else {
      window.history.pushState(null, "", "#workers/" + worker);
      window.dispatchEvent(new HashChangeEvent("hashchange"));
    }
  };
  const recent =
    c.data?.moves.filter(
      (m) => Date.parse(c.data!.at) - Date.parse(m.observed_at) < 15000,
    ) || [];
  return (
    <section className={"panel mapPanel" + (full ? " large" : "")}>
      <div className="panelHead">
        <h2>{full ? "Worker connections" : "Network topology"}</h2>
        {full ? (
          <div className="tools">
            <button
              className="icon"
              aria-label="Zoom out"
              onClick={() => scale(Math.max(0.8, zoom - 0.2))}
            >
              <Minus />
            </button>
            <button
              aria-label="Fit network"
              className="icon"
              onClick={() => scale(1)}
            >
              <Scan />
            </button>
            <button
              className="icon"
              aria-label="Zoom in"
              onClick={() => scale(Math.min(2, zoom + 0.2))}
            >
              <Plus />
            </button>
          </div>
        ) : (
          <a
            className="icon"
            aria-label="Open network topology"
            href="#topology"
          >
            <ArrowUpRight />
          </a>
        )}
      </div>
      <div className="mapScroll">
        <div className="board" style={{ width: zoom * 100 + "%" }}>
          <svg
            viewBox="0 0 600 240"
            role="img"
            aria-label={
              schematic
                ? "Connection schematic with an unassigned controller and worker positions"
                : "Assignments between the controller and " +
                  slice.length +
                  " workers"
            }
          >
            <defs>
              <filter id="shadow" x="-50%" y="-50%" width="200%" height="220%">
                <feDropShadow
                  dx="0"
                  dy="8"
                  stdDeviation="6"
                  floodColor="#485396"
                  floodOpacity=".2"
                />
              </filter>
              {[
                ["core", "#928dff", "#4e40f0"],
                ["coreFront", "#7c76fa", "#3725bc"],
                ["edge", "#fff", "#e8edff"],
                ["edgeFront", "#eff4ff", "#b7c2df"],
              ].map(([key, left, right]) => (
                <linearGradient
                  key={key}
                  id={key}
                  x2="1"
                  y2={key.includes("Front") ? "0" : "1"}
                >
                  <stop stopColor={left} />
                  <stop
                    offset=".5"
                    stopColor={key === "coreFront" ? "#6359ed" : left}
                  />
                  <stop
                    offset=".51"
                    stopColor={key.endsWith("Front") ? right : left}
                  />
                  <stop offset="1" stopColor={right} />
                </linearGradient>
              ))}
            </defs>
            <g fill="none" stroke="#dae0fc" strokeWidth="1">
              <path
                d="M-16 122L280 -26M-16 108L280 256M320 -26L616 122M320 256L616 108M-20 10L490 265M-20 226L490 -29M110 -29L620 226M110 265L620 10"
                strokeDasharray="4 5"
              />
              <path d="M126 115l174-87 174 87-174 87Z" strokeDasharray="2 5" />
            </g>
            {points.map(([x, y], i) => {
              const w = slice[i],
                left = x < 300,
                dir = left ? 1 : -1;
              const d =
                "M" +
                x +
                " " +
                y +
                " h" +
                dir * (Math.abs(x - 300) - Math.abs(y - 115) * 2) +
                " L300 115";
              const moving =
                w &&
                recent.find(
                  (m) => m.worker_id === w.id && m.task_id === w.task_id,
                );
              return (
                <g key={i}>
                  <path
                    d={d}
                    fill="none"
                    stroke={w && enabled(w) ? "#756aff" : "#9faee3"}
                    strokeWidth="1.8"
                    strokeDasharray={!w || !enabled(w) ? "5 5" : "none"}
                  />
                  <circle
                    cx={x + dir * (Math.abs(x - 300) - Math.abs(y - 115) * 2)}
                    cy={y}
                    r="3.7"
                    fill="#7369ef"
                    stroke="#fff"
                    strokeWidth="1.5"
                  />
                  {w?.task_id && (
                    <path
                      key={moving?.id || w.task_id}
                      d={d}
                      fill="none"
                      className="transfer"
                      stroke={moving ? "#f79b34" : "#14ae98"}
                      strokeWidth={moving ? 5 : 3}
                    />
                  )}
                  <g
                    transform={
                      "translate(" + x + " " + (y - 14) + ") scale(.61)"
                    }
                    opacity={w && !enabled(w) ? 0.55 : 1}
                  >
                    <Rack online={w && enabled(w)} />
                  </g>
                </g>
              );
            })}
            <g transform="translate(300 87) scale(1.1)">
              <Rack main online={!!c.data && !c.error} />
            </g>
          </svg>
          <button
            className="mapNode centerNode"
            style={{ left: "50%", top: "73%" }}
            onClick={c.connect}
          >
            Controller
          </button>
          {slice.map((w, i) => (
            <button
              className={"mapNode " + (selected === w.id ? "selected" : "")}
              title={w.id + " · " + w.health}
              key={w.id}
              onClick={() => go(w.id)}
              style={{
                left: points[i][0] / 6 + "%",
                top: (points[i][1] + 31) / 2.4 + "%",
              }}
            >
              <i className={w.health.toLowerCase()} />
              <span>{w.id}</span>
            </button>
          ))}
        </div>
      </div>
      <footer className="mapLegend">
        {schematic ? (
          <span>
            <Network />
            Connection schematic
          </span>
        ) : (
          <>
            <span>
              <i className="online" />
              Online
            </span>
            <span>
              <i className="busy" />
              Busy
            </span>
            <span>
              <i />
              Other
            </span>
          </>
        )}
        {pages > 1 ? (
          <div className="tools">
            <button
              className="icon ghost"
              aria-label="Previous workers"
              disabled={!current}
              onClick={() => show(current - 1)}
            >
              <ChevronLeft />
            </button>
            {current + 1}/{pages}
            <button
              className="icon ghost"
              aria-label="Next workers"
              disabled={current + 1 === pages}
              onClick={() => show(current + 1)}
            >
              <ChevronRight />
            </button>
          </div>
        ) : (
          <span>
            {schematic
              ? c.data
                ? "No registered workers"
                : c.token
                  ? "Awaiting data"
                  : "No live data"
              : workers.length + " registered"}
          </span>
        )}
      </footer>
    </section>
  );
}

export function Topology({ c }: { c: Cluster }) {
  const [selected, pick] = useState("");
  const rows = c.data?.workers || [];
  const worker = rows.find((w) => w.id === selected) || rows[0];
  return (
    <>
      <div className="split">
        <MapPanel full c={c} select={pick} selected={worker?.id} />
        <section className="panel">
          <div className="panelHead">
            <h2>Selected worker</h2>
          </div>
          {worker ? (
            <div className="padded">
              <div className="between">
                <a className="inline" href={"#workers/" + worker.id}>
                  {worker.id}
                  <ArrowUpRight />
                </a>
                <Badge state={worker.health} />
              </div>
              <Utilization w={worker} />
              <KeyValue
                items={[
                  [
                    "Workload",
                    worker.job_id ? (
                      <JobLink job={worker.job_id} />
                    ) : (
                      "Unassigned"
                    ),
                  ],
                  ["Task", worker.task_id?.slice(0, 8)],
                  ["Attempt", worker.task_id ? worker.attempts : null],
                  ["Status", title(worker.health_reason)],
                ]}
              />
            </div>
          ) : c.data ? (
            <Empty>Register a worker to inspect assignments.</Empty>
          ) : (
            <Access c={c} />
          )}
        </section>
      </div>
      <section className="panel">
        <div className="panelHead">
          <h2>Recent reassignments</h2>
        </div>
        {c.data?.moves.length ? (
          <div className="scroll">
            <table>
              <thead>
                <tr>
                  <th>Time</th>
                  <th>Workload</th>
                  <th>Task</th>
                  <th>From</th>
                  <th>To</th>
                </tr>
              </thead>
              <tbody>
                {c.data.moves.map((m) => (
                  <tr key={m.id}>
                    <td>{time(m.observed_at)}</td>
                    <td>
                      <JobLink job={m.job_id} />
                    </td>
                    <td>{m.task_id.slice(0, 8)}</td>
                    <td>{m.source}</td>
                    <td>{m.worker_id}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <Empty>
            {c.data
              ? "No recovery reassignments recorded."
              : "Connect to view reassignment events."}
          </Empty>
        )}
      </section>
    </>
  );
}
function Utilization({ w }: { w: Worker }) {
  const h = w.hardware_profile;
  return (
    <div className="usage">
      {[h?.cpu_utilization_percent, ramUsed(h)].map((v, i) => (
        <div key={i}>
          <div className="between">
            <span>{i ? "RAM" : "CPU"} utilization</span>
            <b>{v != null ? format(v) + "%" : "—"}</b>
          </div>
          <Meter value={v} />
        </div>
      ))}
    </div>
  );
}
export function Workers({ c, focus = "" }: { c: Cluster; focus?: string }) {
  const [q, filter] = useState(""),
    [page, setPage] = useState<{ index: number; focus: string }>(),
    [pending, busy] = useState(false),
    [err, error] = useState("");
  const all = c.data?.workers || [];
  const workers = c.data?.workers;
  const rows = useMemo(() => {
    const term = q.toLowerCase();
    return (workers || []).filter((w) =>
      (w.id + " " + w.health).toLowerCase().includes(term),
    );
  }, [workers, q]);
  const pageSize = 24;
  const pages = Math.max(1, Math.ceil(rows.length / pageSize));
  const focused = rows.findIndex((w) => w.id === focus);
  const current = page && page.focus === focus
    ? Math.min(page.index, pages - 1)
    : Math.max(0, Math.floor(focused / pageSize));
  const visible = rows.slice(current * pageSize, (current + 1) * pageSize);
  const w = rows[focused] || visible[0];
  const h = w?.hardware_profile;
  async function drain() {
    busy(true);
    error("");
    try {
      await request("/v1/workers/" + w.id + "/drain", c.token, {
        method: w.draining ? "DELETE" : "PUT",
        signal: AbortSignal.timeout(9000),
      });
      c.refresh();
    } catch (e) {
      error(message(e));
    } finally {
      busy(false);
    }
  }
  if (!c.data)
    return (
      <section className="panel">
        <Access c={c} />
      </section>
    );
  return (
    <div className="detailGrid">
      <section className="panel workerList">
        <div className="panelHead">
          <h2>Registry ({all.length})</h2>
        </div>
        <label className="filter">
          <Search />
          <input
            placeholder="Find worker"
            aria-label="Filter workers"
            value={q}
            onChange={(e) => {
              filter(e.target.value);
              setPage(undefined);
            }}
          />
        </label>
        {pages > 1 && (
          <div className="panelHead" aria-label="Registry pages" role="group">
            <span>
              {current * pageSize + 1}–{current * pageSize + visible.length} of {rows.length}
            </span>
            <div className="tools">
              <button
                className="icon ghost"
                aria-label="Previous registry page"
                disabled={current === 0}
                onClick={() => setPage({ index: current - 1, focus })}
              >
                <ChevronLeft />
              </button>
              <button
                className="icon ghost"
                aria-label="Next registry page"
                disabled={current === pages - 1}
                onClick={() => setPage({ index: current + 1, focus })}
              >
                <ChevronRight />
              </button>
            </div>
          </div>
        )}
        {!rows.length ? (
          <Empty>{all.length ? "No matches." : "No workers registered."}</Empty>
        ) : (
          visible.map((r) => (
            <a
              key={r.id}
              href={"#workers/" + r.id}
              aria-current={r.id === w.id ? "true" : undefined}
            >
              <Server />
              <span>{r.id}</span>
              <Badge state={r.health} />
            </a>
          ))
        )}
      </section>
      {w && (
        <div className="stack">
          <section className="panel">
            <div className="panelHead">
              <h2>{w.id}</h2>
              <button onClick={drain} disabled={pending || !!c.error}>
                {w.draining ? <Play /> : <Pause />}
                {w.draining ? "Resume admission" : "Drain worker"}
              </button>
            </div>
            <div className="padded">
              {err && <p role="alert">{err}</p>}
              <div className="between">
                <Badge state={w.health} />
                {title(w.health_reason)}
              </div>
              <Utilization w={w} />
              {!h && (
                <p>
                  <Unplug /> Telemetry unavailable or expired
                </p>
              )}
              <KeyValue
                items={[
                  ["Processor", h?.cpu_model],
                  [
                    "Cores",
                    h
                      ? (h.physical_cores ?? "—") +
                        " physical / " +
                        (h.logical_cores ?? "—") +
                        " logical"
                      : null,
                  ],
                  [
                    "Platform",
                    h ? h.operating_system + " / " + h.cpu_architecture : null,
                  ],
                  [
                    "Memory available",
                    bytes(h?.ram_available_bytes) +
                      " / " +
                      bytes(h?.ram_total_bytes),
                  ],
                  ["Free storage", bytes(h?.storage_available_bytes)],
                  [
                    "Graphics",
                    h?.gpus?.devices
                      ?.map((g) => g.model || g.vendor_id)
                      .join(", ") || "Not reported",
                  ],
                  [
                    "Battery",
                    (h?.battery_percent != null
                      ? h.battery_percent + "%"
                      : "—") +
                      (h?.charging == null
                        ? ""
                        : h.charging
                          ? " · Charging"
                          : " · On battery"),
                  ],
                  [
                    "Power policy",
                    h?.power_participation &&
                      title(
                        h.power_participation.replace(
                          "POWER_PARTICIPATION_",
                          "",
                        ),
                      ),
                  ],
                  ["Last heartbeat", time(w.heartbeat_at)],
                  ["Profile received", time(w.telemetry_received_at)],
                ]}
              />
            </div>
          </section>
          <section className="panel">
            <div className="panelHead">
              <h2>Contribution limits</h2>
              <Cpu />
            </div>
            <div className="padded">
              <KeyValue
                items={[
                  ["CPU slots", h?.limits.cpu_slots ?? w.cpu_slots],
                  [
                    "Memory",
                    bytes((h?.limits.memory_mib ?? w.memory_mib) * 1048576),
                  ],
                  ["Concurrent tasks", h?.limits.concurrent_tasks],
                  [
                    "Dataset execution",
                    w.dataset_execution
                      ? "Single active slot"
                      : "Telemetry only",
                  ],
                ]}
              />
            </div>
          </section>
          <WorkerCapabilities c={c} worker={w} />
          <section className="panel">
            <div className="panelHead">
              <h2>Connection history</h2>
              <HardDrive />
            </div>
            <div className="padded">
              <KeyValue
                items={[["Last registration", time(w.registered_at)]]}
              />
              {w.history?.map((e, i) => (
                <div className="event" key={i}>
                  <time>{time(e.observed_at)}</time>
                  {title(e.event)}
                </div>
              ))}
            </div>
          </section>
        </div>
      )}
    </div>
  );
}
