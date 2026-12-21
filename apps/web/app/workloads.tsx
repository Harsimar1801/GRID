import { useState } from "react";
import { RuntimeLog } from "./runtime-log";
import { Artifacts } from "./artifacts";
import {
  Server,
  Cpu,
  MemoryStick,
  Activity,
  ArrowRight,
  ChevronRight,
  Search,
  FileText,
  Download,
  Clock,
  CircleDot,
  CircleCheck,
  Cable,
  HeartPulse,
  RefreshCw,
  PlayCircle,
  ListTodo,
} from "lucide-react";
import {
  Cluster,
  Job,
  ETA,
  Task,
  Activity as Journal,
  capacity,
  enabled,
  format,
  time,
  bytes,
  duration,
  request,
  message,
  title,
  useRead,
} from "./api";
import { Empty, Access, Badge, KeyValue, Meter, id } from "./ui";
import { MapPanel } from "./network";
import { operations } from "./create";
export const jobName = (j: Job) =>
  j.name ||
  operations[j.kind || ""] ||
  (j.kind?.startsWith("grid.") ? j.kind : "Line count");
function stats(c: Cluster) {
  const workers = c.data?.workers || [];
  const offered = workers.map(capacity).filter((x) => x.eligible);
  const cpu = offered.every((x) => x.cpu != null)
    ? offered.reduce((a, b) => a + b.cpu!, 0)
    : null;
  const ram = offered.every((x) => x.ram != null)
    ? offered.reduce((a, b) => a + b.ram!, 0)
    : null;
  return {
    active: workers.filter(enabled).length,
    total: workers.length,
    cpu,
    ram,
  };
}
export function Overview({ c }: { c: Cluster }) {
  const { active, total, cpu, ram } = stats(c);
  const data = c.data;
  const warnings = data?.workers.filter(
    (w) => !["ONLINE", "BUSY", "DRAINING"].includes(w.health) || w.overloaded,
  ).length;
  const metrics = [
    [
      Server,
      "Active workers",
      data ? active : "—",
      data ? "/ " + total : "",
      "Registered workers excluding suspected and offline workers",
    ],
    [
      Cpu,
      "Available CPU",
      data && cpu != null ? format(cpu, 2) : "—",
      "cores",
      "Idle execution workers, capped by live CPU headroom and contributions",
    ],
    [
      MemoryStick,
      "Available RAM",
      data && ram != null ? format(ram / 1073741824, 2) : "—",
      "GiB",
      "Free memory on idle execution workers, capped by contribution limits",
    ],
    [
      Activity,
      "Throughput",
      data?.throughput ?? "—",
      "parts/min",
      "Partition results committed in the last 60 seconds",
    ],
  ] as const;
  const known = !!data && !c.error;
  const controller =
    c.status === "Read only" || known
      ? "Online"
      : c.status === "Connecting"
        ? "Connecting"
        : c.status === "Disconnected"
          ? "Offline"
          : c.status;
  const unavailable = known ? "Idle" : "Unknown";
  const checks = [
    [Cable, "Controller", controller],
    [
      Server,
      "Worker pool",
      !known ? "Unknown" : !total ? "Empty" : warnings ? "Degraded" : "Healthy",
    ],
    [
      PlayCircle,
      "Running workloads",
      known ? String(c.jobs.filter((j) => j.state === "running").length) : "—",
    ],
    [
      ListTodo,
      "Pending partitions",
      known ? String(data.queue.pending || 0) : "—",
    ],
    [
      RefreshCw,
      "Retry queue",
      known && data.queue.retrying ? String(data.queue.retrying) : unavailable,
    ],
  ] as const;
  return (
    <>
      <section className="metrics" aria-label="Cluster metrics">
        {metrics.map(([Icon, label, val, unit, tip]) => (
          <div key={label} title={tip}>
            <div className="metricLabel">
              <span>
                <Icon />
              </span>
              {label}
            </div>
            <b>{val}</b> <small>{unit}</small>
          </div>
        ))}
      </section>
      <div className="split">
        <MapPanel c={c} />
        <section className="panel health">
          <div className="panelHead">
            <h2>Cluster health</h2>
            <HeartPulse />
          </div>
          <div className="checks">
            {checks.map(([Icon, label, value]) => (
              <div key={label}>
                <Icon />
                <span>{label}</span>
                {label === "Controller" || label === "Worker pool" ? (
                  <Badge state={value} />
                ) : (
                  <b>{value}</b>
                )}
              </div>
            ))}
          </div>
          <footer>
            {data ? (
              <>
                <Clock />
                Snapshot at {new Date(data.at).toLocaleTimeString()}
              </>
            ) : (
              <button className="link" onClick={c.connect}>
                Connect as operator
                <ArrowRight />
              </button>
            )}
          </footer>
        </section>
      </div>
      <Jobs c={c} recent />
    </>
  );
}
export function Jobs({ c, recent = false }: { c: Cluster; recent?: boolean }) {
  const [q, set] = useState(""),
    [filter, change] = useState("all");
  const rows = c.jobs
    .filter(
      (j) =>
        (filter === "all" || j.state === filter) &&
        (j.id + " " + jobName(j) + " " + j.kind)
          .toLowerCase()
          .includes(q.toLowerCase()),
    )
    .slice(0, recent ? 5 : undefined);
  return (
    <section className="panel jobs">
      <div className="panelHead">
        <h2>{recent ? "Recent workloads" : "Workload history"}</h2>
        {recent ? (
          <a className="link" href="#workloads">
            View all
            <ArrowRight />
          </a>
        ) : (
          <select
            aria-label="Filter by state"
            value={filter}
            onChange={(e) => change(e.target.value)}
          >
            {[
              "all",
              "running",
              "queued",
              "succeeded",
              "failed",
              "cancelled",
            ].map((v) => (
              <option value={v} key={v}>
                {v === "all" ? "All states" : title(v)}
              </option>
            ))}
          </select>
        )}
      </div>
      {!recent && (
        <label className="filter">
          <Search />
          <input
            aria-label="Search workloads"
            placeholder="Find by name, operation or ID"
            value={q}
            onChange={(e) => set(e.target.value)}
          />
        </label>
      )}
      <div className="scroll">
        <table>
          <thead>
            <tr>
              <th>Workload</th>
              <th>Status</th>
              <th>Progress</th>
              <th>Partitions</th>
              <th>Submitted</th>
              <th aria-label="Open" />
            </tr>
          </thead>
          <tbody>
            {rows.map((j) => (
              <tr
                key={j.id}
                className="clickable"
                onClick={() => (location.hash = "workloads/" + j.id)}
              >
                <td>
                  <a className="workName" href={"#workloads/" + j.id}>
                    <span>
                      <FileText />
                    </span>
                    <div>
                      {jobName(j)}
                      <small>
                        {j.kind || "dataset.lines.v1"} / {id(j.id)}
                      </small>
                    </div>
                  </a>
                </td>
                <td>
                  <Badge state={j.state} />
                </td>
                <td>
                  <Progress j={j} />
                </td>
                <td>
                  {j.completed} / {j.partitions}
                </td>
                <td>{time(j.created_at)}</td>
                <td>
                  <ChevronRight />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {!rows.length && (
        <Empty loading={c.status === "Connecting"}>
          {c.jobs.length ? (
            "No matching workloads."
          ) : c.status === "Connecting" ? (
            "Reading workload history…"
          ) : c.error ? (
            "Workload history unavailable."
          ) : (
            <>
              No workloads yet.{" "}
              <a href="#create" className="link">
                Create a workload
              </a>
            </>
          )}
        </Empty>
      )}
    </section>
  );
}
function Progress({ j }: { j: Job }) {
  const pct = Math.floor((j.completed / Math.max(1, j.partitions)) * 100);
  return (
    <div className="progress">
      <Meter value={pct} />
      {pct}%
    </div>
  );
}
function forecast(eta?: ETA) {
  if (eta?.remaining_seconds != null) return duration(eta.remaining_seconds);
  if (eta?.lower_seconds != null && eta.upper_seconds != null)
    return duration(eta.lower_seconds) + " – " + duration(eta.upper_seconds);
  return "—";
}
function DownloadButton({
  job,
  c,
  task,
}: {
  job: Job;
  c: Cluster;
  task?: string;
}) {
  const [pending, busy] = useState(false),
    [error, set] = useState("");
  async function download() {
    set("");
    busy(true);
    try {
      const legacy = job.kind === "dataset.lines.v1";
      if (legacy && job.lines == null)
        throw new Error("Reconnect as an operator to download this result.");
      const res = legacy
        ? null
        : await request(
            task
              ? "/v1/tasks/" + task + "/result"
              : "/v1/jobs/" + job.id + "/artifact",
            c.token,
          );
      const file =
        (await res?.blob()) ??
        new Blob([JSON.stringify({ lines: job.lines })], {
          type: "application/json",
        });
      const a = document.createElement("a");
      a.href = URL.createObjectURL(file);
      a.download =
        "grid-" +
        job.id +
        "." +
        (res?.headers
          .get("Content-Disposition")
          ?.match(/\.(csv|txt|jsonl|json|zip)"/)?.[1] || "json");
      a.click();
      setTimeout(() => URL.revokeObjectURL(a.href), 30000);
    } catch (e) {
      set(message(e));
    } finally {
      busy(false);
    }
  }
  return (
    <div>
      {error && <span role="alert">{error}</span>}
      <button onClick={download} disabled={pending}>
        <Download />
        {pending ? "Preparing…" : "Download result"}
      </button>
    </div>
  );
}
export function Details({
  job,
  c,
  view,
}: {
  job: string;
  c: Cluster;
  view?: string;
}) {
  const [chosen, select] = useState("");
  const [logTaskID, selectLogTask] = useState("");
  const t = useRead<Task[]>(
    c.token ? "/v1/jobs/" + job + "/tasks" : "",
    c.token,
    c.revision,
  );
  const a = useRead<Journal>(
    c.token ? "/v1/console/activity?job=" + job : "",
    c.token,
    c.revision,
  );
  const e = useRead<ETA>(
    c.token ? "/v1/jobs/" + job + "/eta" : "",
    c.token,
    c.revision,
    5000,
  );
  const j = c.jobs.find((x) => x.id === job);
  const canShowComputeGraph =
    !!j &&
    j.partitions > 1 &&
    [
      "grid.c.v1",
      "grid.cpp.v1",
      "grid.java.v1",
      "grid.python.v1",
      "grid.scientific.v1",
    ].includes(j.kind || "");
  const g = useRead<{
    kind: string;
    tasks: {
      ordinal: number;
      name?: string;
      waiting_for_dependencies: boolean;
    }[];
    result?: { values?: number[]; sum?: number };
  }>(
    c.token && canShowComputeGraph ? "/v1/jobs/" + job + "/application" : "",
    c.token,
    c.revision,
  );
  if (!j)
    return (
      <section className="panel">
        {!c.data ? (
          <Access c={c} />
        ) : (
          <Empty error>Workload unavailable. Check its ID.</Empty>
        )}
      </section>
    );
  const tasks = t.data || [],
    eta = e.data;
  const journal = a.data;
  // Runtime graph submissions store the final task last.
  const outputTask = tasks[tasks.length - 1];
  const segmentedVideo = j.kind === "grid.video.v1" && tasks.length > 1;
  const splitBuild =
    ["grid.c.v1", "grid.cpp.v1"].includes(j.kind || "") && tasks.length > 1;
  const splitRender = j.kind === "grid.render.v1" && tasks.length > 1;
  const computeGraph =
    g.data?.kind === "grid.science-shards.v1" ||
    g.data?.kind === "grid.project-parallel.v1";
  const runtimeGraph =
    segmentedVideo || splitBuild || splitRender || computeGraph;
  const logTask = tasks.find((task) => task.id === logTaskID) || tasks[0];
  function taskLabel(index: number) {
    if (computeGraph)
      return index === tasks.length - 1
        ? "Aggregate"
        : g.data?.tasks[index]?.name || "Compute task " + (index + 1);
    if (splitBuild)
      return index === tasks.length - 1
        ? "Link"
        : "Compile unit " + (index + 1);
    if (splitRender)
      return index === tasks.length - 1
        ? "Frame archive"
        : "Frame range " + (index + 1);
    if (!segmentedVideo) return "Partition " + (index + 1);
    return index === tasks.length - 1 ? "Assembly" : "Segment " + (index + 1);
  }
  const remote = j.kind?.startsWith("grid.") && j.kind !== "grid.cpu.v1";
  const tab =
    chosen ||
    (remote && view === "artifacts"
      ? "Artifact explorer"
      : remote && view === "monitor"
        ? "Execution logs"
        : "Partitions");
  const logs =
    journal?.attempts
      .flatMap((r) => [
        { at: r.leased_at, label: "Leased", r },
        {
          at: r.started_at,
          label: r.restored_batches
            ? "Started from batch " + r.restored_batches
            : "Started",
          r,
        },
        {
          at: r.ended_at,
          label:
            title(r.outcome || "") +
            (r.failure_class ? " · " + title(r.failure_class) : ""),
          r,
        },
      ])
      .filter((x) => x.at)
      .sort((a, b) => Date.parse(b.at!) - Date.parse(a.at!)) || [];
  const events =
    (tab === "Checkpoint history" ? journal?.checkpoints : journal?.recovery) ||
    [];
  const trouble = t.error || a.error || e.error;
  return (
    <>
      <section className="panel">
        <div className="panelHead">
          <h2>{jobName(j)}</h2>
          <Badge state={j.state} />
        </div>
        <div className="padded">
          <div className="between wrap">
            <code>{job}</code>
            {remote && c.token && (
              <div className="tools wrap">
                <a
                  className="button"
                  onClick={() => select("Execution logs")}
                  href={"#workloads/" + job + "/monitor"}
                >
                  Execution monitor
                </a>
                <a
                  className="button"
                  onClick={() => select("Artifact explorer")}
                  href={"#workloads/" + job + "/artifacts"}
                >
                  Artifacts
                </a>
              </div>
            )}
            {j.state === "succeeded" && c.token && (!remote || outputTask) && (
              <DownloadButton
                c={c}
                job={j}
                task={remote ? outputTask?.id : undefined}
              />
            )}
          </div>
          <div className="statLine">
            <div>
              Committed
              <b>
                {j.completed} / {j.partitions}
              </b>
              <Progress j={j} />
            </div>
            <div>
              Remaining time<b>{forecast(eta)}</b>
              <small>
                {eta
                  ? eta.confidence === "unavailable"
                    ? title(eta.reason)
                    : title(eta.confidence) +
                      (eta.confidence === "complete" ? "" : " confidence")
                  : "Waiting for forecast"}
              </small>
            </div>
            <div>
              Eligible slots<b>{eta?.eligible_slots ?? "—"}</b>
              <small>Checkpointed {bytes(eta?.checkpoint_bytes)}</small>
            </div>
          </div>
          {computeGraph && g.data?.result && (
            <details open>
              <summary>Aggregated result</summary>
              <pre>{JSON.stringify(g.data.result, null, 2)}</pre>
            </details>
          )}
          {j.kind && (
            <KeyValue
              items={[
                ["Operation", operations[j.kind] || j.kind],
                [
                  "Minimum capacity",
                  j.min_cpu / 100 + " CPU · " + j.min_ram_mib + " MiB",
                ],
                ["Priority", j.priority],
                ["Submitted", time(j.created_at)],
              ]}
            />
          )}
        </div>
      </section>
      {!c.token ? (
        <section className="panel">
          <Access c={c} />
        </section>
      ) : (
        <>
          {trouble && (
            <div role="alert" className="notice">
              {trouble}
            </div>
          )}
          <section className="panel">
            <div className="tabs">
              {[
                "Partitions",
                "Execution logs",
                "Checkpoint history",
                "Recovery events",
                ...(remote ? ["Artifact explorer"] : []),
              ].map((x) => (
                <button
                  key={x}
                  onClick={() => select(x)}
                  aria-pressed={tab === x}
                >
                  {x}
                </button>
              ))}
            </div>
            {tab === "Partitions" ? (
              <>
                <div className="blocks" aria-label="Partition states">
                  {tasks.map((x, i) => (
                    <span
                      key={x.id}
                      className={x.state}
                      title={
                        taskLabel(i) +
                        " · " +
                        x.state +
                        " " +
                        (x.worker_id || "")
                      }
                    />
                  ))}
                </div>
                <div className="scroll">
                  <table>
                    <thead>
                      <tr>
                        <th>
                          {segmentedVideo
                            ? "Video task"
                            : runtimeGraph
                              ? "Task"
                              : "Partition"}
                        </th>
                        <th>Status</th>
                        <th>Last worker</th>
                        <th>Attempts</th>
                        <th>Lease deadline</th>
                      </tr>
                    </thead>
                    <tbody>
                      {tasks.map((x, i) => (
                        <tr key={x.id}>
                          <td>
                            {runtimeGraph ? taskLabel(i) : i + 1}{" "}
                            <code>{id(x.id)}</code>
                          </td>
                          <td>
                            <Badge state={x.state} />
                            {computeGraph &&
                              g.data?.tasks[i]?.waiting_for_dependencies && (
                                <small> Waiting for dependencies</small>
                              )}
                            {x.video_percent != null && (
                              <small> {x.video_percent}%</small>
                            )}
                          </td>
                          <td>
                            {x.worker_id ||
                              journal?.attempts.find((y) => y.task_id === x.id)
                                ?.worker_id ||
                              "—"}
                          </td>
                          <td>{x.attempts}</td>
                          <td>{time(x.expires_at)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
                {!t.data && !t.error && <Empty loading>Reading tasks…</Empty>}
              </>
            ) : tab === "Artifact explorer" ? (
              !["succeeded", "failed", "cancelled"].includes(j.state) ? (
                <Empty>Artifacts are available after the attempt ends.</Empty>
              ) : outputTask ? (
                <Artifacts
                  key={outputTask.id}
                  c={c}
                  job={job}
                  task={outputTask.id}
                />
              ) : (
                <Empty error={!!t.error} loading={!t.data && !t.error}>
                  {t.error || (t.data ? "No task found." : "Reading tasks…")}
                </Empty>
              )
            ) : tab === "Execution logs" && remote && !logTask ? (
              <Empty error={!!t.error} loading={!t.data && !t.error}>
                {t.error || (t.data ? "No task found." : "Reading tasks…")}
              </Empty>
            ) : tab === "Execution logs" && remote && logTask ? (
              <div className="padded">
                {(splitBuild || splitRender || computeGraph) && (
                  <label>
                    Execution task
                    <select
                      value={logTask.id}
                      onChange={(event) => selectLogTask(event.target.value)}
                    >
                      {tasks.map((task, index) => (
                        <option key={task.id} value={task.id}>
                          {taskLabel(index)}
                        </option>
                      ))}
                    </select>
                  </label>
                )}
                <RuntimeLog
                  key={job + logTask.id}
                  job={job}
                  task={logTask.id}
                  token={c.token}
                />
              </div>
            ) : (
              <div className="padded">
                {tab === "Execution logs"
                  ? logs.map(({ at, label, r }, i) => (
                      <div className="event" key={i}>
                        <time>{time(at)}</time>
                        <CircleDot />
                        <code>
                          {id(r.task_id)} / {r.ordinal}
                        </code>
                        <b>{label}</b>
                        {r.worker_id}
                      </div>
                    ))
                  : events.map((x, i) => (
                      <div className="event" key={i}>
                        <time>{time(x.observed_at)}</time>
                        <CircleCheck />
                        <code>
                          {id(x.task_id)} / {x.ordinal}
                        </code>
                        <b>{title(x.event)}</b>
                        {x.worker_id}{" "}
                        {x.reason
                          ? title(x.reason)
                          : x.records != null && x.batches != null
                            ? x.records + " records · batch " + x.batches
                            : ""}
                      </div>
                    ))}
                {!(tab === "Execution logs" ? logs : events).length && (
                  <Empty loading={!journal && !a.error}>
                    {journal
                      ? "No events recorded."
                      : a.error || "Reading history…"}
                  </Empty>
                )}
              </div>
            )}
          </section>
        </>
      )}
    </>
  );
}
