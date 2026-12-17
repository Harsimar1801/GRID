import { useState } from "react";
import {
  Job,
  Worker,
  Cluster,
  Decision,
  Run,
  format,
  bytes,
  capacity,
  time,
  duration,
  title,
  useRead,
} from "./api";
import { id, Access, Empty, JobLink, KeyValue, Meter } from "./ui";
function reason(w: Worker, j?: Job) {
  if (w.health !== "ONLINE") return title(w.health_reason);
  if (w.overloaded) return "Overloaded";
  if (!w.dataset_execution) return "Telemetry only";
  if (!j) return "Available";
  if (j.kind !== "dataset.lines.v1" && !w.predefined_operations)
    return "No managed operations";
  if (j.batch_checkpoints && w.checkpoint_version !== 1)
    return "No batch support";
  const { cpu, ram } = capacity(w);
  if ((cpu ?? w.cpu_slots) < j.min_cpu / 100) return "Insufficient CPU";
  if ((ram ?? w.memory_mib * 1048576) < j.min_ram_mib * 1048576)
    return "Insufficient RAM";
  return "Meets requirements";
}
export function Scheduler({ c }: { c: Cluster }) {
  const [choice, select] = useState(""),
    [focus, pick] = useState("");
  const decisions = useRead<Decision[]>(
    c.token ? "/v1/console/decisions" : "",
    c.token,
    c.revision,
    15000,
  );
  if (!c.data)
    return (
      <section className="panel">
        <Access c={c} />
      </section>
    );
  const j =
    c.jobs.find((x) => x.id === choice) ||
    c.jobs.find((x) => ["queued", "running"].includes(x.state)) ||
    c.jobs[0];
  const total = Object.values(c.data.queue).reduce((n, x) => n + x, 0);
  const records = decisions.data || [];
  const active =
    records.find((x) => x.task_id + x.ordinal === focus) || records[0];
  const d = active?.decision;
  const runtime = d?.runtime;
  const placement = records.find((x) => x.job_id === j?.id)?.decision;
  return (
    <>
      <div className="split equal">
        <section className="panel">
          <div className="panelHead">
            <h2>Queue distribution</h2>
            {total} tasks
          </div>
          <div className="padded">
            {["pending", "leased", "running", "checkpointed", "retrying"].map(
              (k) => (
                <div className="queueRow" key={k}>
                  <span>{title(k)}</span>
                  <Meter
                    value={total ? (100 * (c.data!.queue[k] || 0)) / total : 0}
                  />
                  <b>{c.data!.queue[k] || 0}</b>
                </div>
              ),
            )}
          </div>
        </section>
        <section className="panel">
          <div className="panelHead">
            <h2>Worker eligibility</h2>
          </div>
          <div className="padded">
            {j && (
              <select
                aria-label="Workload for eligibility"
                value={j.id}
                onChange={(e) => select(e.target.value)}
              >
                {c.jobs.map((x) => (
                  <option key={x.id} value={x.id}>
                    {x.name || x.kind} / {id(x.id)}
                  </option>
                ))}
              </select>
            )}
            {j?.kind?.startsWith("grid.") && j.kind !== "grid.cpu.v1" ? (
              <>
                {placement?.runtime ? (
                  <KeyValue
                    items={[
                      ["Last assignment", placement.worker],
                      ["Eligible at claim", placement.eligible],
                      ...exclusions(placement.runtime.excluded),
                    ]}
                  />
                ) : (
                  <p>No recent placement decision for this workload.</p>
                )}
                <a className="link" href="#runtimes">
                  Check current runtime preparation
                </a>
              </>
            ) : (
              <>
                <KeyValue
                  items={c.data.workers.map((w) => [w.id, reason(w, j)])}
                />
                {!c.data.workers.length ? (
                  <Empty>No registered workers</Empty>
                ) : (
                  <small>
                    Current resource and capability checks. Poll timing, queue
                    order and policy also affect placement.
                  </small>
                )}
              </>
            )}
          </div>
        </section>
      </div>
      <section className="panel">
        <div className="panelHead">
          <h2>Scheduling decisions</h2>
          <small>Latest 100 decisions</small>
        </div>
        {decisions.error && <p role="alert">{decisions.error}</p>}
        {d ? (
          <div className="decision">
            <div className="scroll">
              <table>
                <thead>
                  <tr>
                    <th>Task / attempt</th>
                    <th>Worker</th>
                    <th>Scored / eligible</th>
                    <th>Score</th>
                  </tr>
                </thead>
                <tbody>
                  {records.map((x) => (
                    <tr
                      key={x.task_id + x.ordinal}
                      className={active === x ? "chosen" : ""}
                    >
                      <td>
                        <button
                          className="link"
                          onClick={() => pick(x.task_id + x.ordinal)}
                        >
                          {id(x.task_id)} / {x.ordinal}
                        </button>
                      </td>
                      <td>{x.decision.worker}</td>
                      <td>
                        {x.decision.scored ?? "—"} / {x.decision.eligible}
                      </td>
                      <td>
                        {x.decision.strategy === "round_robin"
                          ? "—"
                          : format(x.decision.score, 3)}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div className="padded">
              <h2>{title(d.strategy)}</h2>
              <KeyValue
                items={[
                  ["Workload", <JobLink key="job" job={active.job_id} />],
                  ["Assigned", time(active.leased_at)],
                  ["Transfer estimate", duration(d.transfer_seconds)],
                  ["Compute estimate", duration(d.compute_seconds)],
                  [
                    "Placement",
                    runtime
                      ? title(runtime.reason)
                      : d.fairness_override
                        ? "Fairness override"
                        : title(d.balance?.action || "policy"),
                  ],
                ]}
              />
              {runtime && (
                <>
                  <h3>Runtime placement</h3>
                  <KeyValue
                    items={[
                      [
                        "Profile",
                        runtime.profile +
                          " " +
                          runtime.version +
                          " / " +
                          runtime.architecture,
                      ],
                      ["Image cached", runtime.image_cached ? "Yes" : "No"],
                      ["Cached project", bytes(runtime.cached_project_bytes)],
                      ["Prepared dependencies", runtime.prepared_dependencies],
                      ["Build cached", runtime.build_cached ? "Yes" : "No"],
                      [
                        "Storage required / free",
                        bytes(runtime.required_storage_bytes) +
                          " / " +
                          bytes(runtime.available_storage_bytes),
                      ],
                      [
                        "Preparation estimate",
                        duration(runtime.preparation_seconds),
                      ],
                      [
                        "Retrieval estimate",
                        duration(runtime.artifact_seconds),
                      ],
                      ["Risk-adjusted estimate", duration(d.task_seconds)],
                      [
                        "Estimate basis",
                        title(runtime.estimate_source) +
                          " · " +
                          runtime.history_samples +
                          " samples",
                      ],
                      ...exclusions(runtime.excluded),
                    ]}
                  />
                </>
              )}
              <h3>Normalized features</h3>
              {d.features.map((x, i) => (
                <div className="queueRow" key={i}>
                  <span>
                    {
                      [
                        "CPU",
                        "Memory",
                        "Load",
                        runtime ? "Service" : "Throughput",
                        "Benchmark",
                        "Network",
                        "Reliability",
                      ][i]
                    }
                  </span>
                  <Meter value={x * 100} />
                  <b>{format(x, 2)}</b>
                </div>
              ))}
            </div>
          </div>
        ) : (
          !decisions.error && (
            <Empty loading={!decisions.data}>
              {decisions.data
                ? "No adaptive assignments recorded."
                : "Loading scheduling decisions…"}
            </Empty>
          )
        )}
      </section>
    </>
  );
}
function exclusions(reasons?: Record<string, number>): [string, number][] {
  return Object.entries(reasons || {}).map(([reason, count]) => [
    "Excluded · " + title(reason),
    count,
  ]);
}
const speed = (r: Run) =>
  r.seconds > 0 ? bytes(r.bytes / r.seconds) + "/s" : "—";
export function Benchmarks({ c }: { c: Cluster }) {
  const results = useRead<Run[]>(
    c.token ? "/v1/console/benchmarks" : "",
    c.token,
    0,
    30000,
  );
  const [chosen, choose] = useState(""),
    [peer, pick] = useState("");
  const runs = results.data || [];
  const single = runs.filter(
    (r) =>
      r.workers === 1 &&
      r.peak_workers === 1 &&
      r.retries === 0 &&
      r.seconds > 0,
  );
  const parallel = runs.filter(
    (r) => (r.peak_workers ?? 0) > 1 && r.retries === 0 && r.seconds > 0,
  );
  const base =
    single.find((r) => r.id === chosen) ||
    single.find((s) => parallel.some((x) => x.signature === s.signature)) ||
    single[0];
  const matches = parallel.filter((x) => x.signature === base?.signature);
  const other = matches.find((x) => x.id === peer) || matches[0];
  if (!c.data)
    return (
      <section className="panel">
        <Access c={c} />
      </section>
    );
  return (
    <>
      <section className="panel">
        <div className="panelHead">
          <h2>Execution comparison</h2>
        </div>
        <div className="padded">
          <p>
            Compare completed runs on the same managed dataset, operation,
            partition plan and admission policy. Duration includes queue time.
            Comparisons exclude retries and require overlap for parallel runs.
          </p>
          <div className="fields">
            {[single, matches].map((list, i) => (
              <label key={i}>
                {i ? "Distributed run" : "Single-worker baseline"}
                <select
                  disabled={!list.length}
                  value={(i ? other : base)?.id || ""}
                  onChange={(e) => (i ? pick : choose)(e.target.value)}
                >
                  {!list.length && <option value="">No matching run</option>}
                  {list.map((r) => (
                    <option key={r.id} value={r.id}>
                      {r.name || r.kind} / {id(r.id)} · {r.workers} worker
                      {r.workers > 1 ? "s" : ""}
                    </option>
                  ))}
                </select>
              </label>
            ))}
          </div>
          {base && other ? (
            <div className="statLine">
              <div>
                Single worker<b>{duration(base.seconds)}</b>
                {speed(base)}
              </div>
              <div>
                Distributed<b>{duration(other.seconds)}</b>
                {speed(other)}
              </div>
              <div>
                Observed speedup
                <b>{format(base.seconds / other.seconds, 2)}×</b>
              </div>
            </div>
          ) : (
            <p>
              Run the same workload first on one worker, then on multiple
              workers to measure speedup.
            </p>
          )}
        </div>
      </section>
      <section className="panel">
        <div className="panelHead">
          <h2>Measured runs</h2>
          <small>Latest 100 managed successes</small>
        </div>
        {results.error && <p role="alert">{results.error}</p>}
        {runs.length ? (
          <div className="scroll">
            <table>
              <thead>
                <tr>
                  <th>Workload</th>
                  <th>Workers</th>
                  <th>Peak parallel</th>
                  <th>Partitions</th>
                  <th>Retries</th>
                  <th>Duration</th>
                  <th>Throughput</th>
                  <th>Recovery</th>
                  <th>ETA error</th>
                </tr>
              </thead>
              <tbody>
                {runs.map((x) => (
                  <tr key={x.id}>
                    <td>
                      <JobLink job={x.id} />
                      <small>{x.kind}</small>
                    </td>
                    <td>{x.workers}</td>
                    <td>{x.peak_workers ?? "—"}</td>
                    <td>{x.partitions}</td>
                    <td>{x.retries}</td>
                    <td>{duration(x.seconds)}</td>
                    <td>{speed(x)}</td>
                    <td>{duration(x.recovery)}</td>
                    <td>{duration(x.eta_error)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          !results.error && (
            <Empty loading={!results.data}>
              {results.data
                ? "No completed managed workloads."
                : "Loading measured runs…"}
            </Empty>
          )
        )}
        <footer>
          Workers include handoffs. Peak parallel counts overlapping successful
          attempts. Worker identities may share a computer. Recovery measures
          mean time from retry to reassignment. ETA error is the mean absolute
          difference between timed execution forecasts and actual remaining
          time. Dashes indicate missing samples.
        </footer>
      </section>
    </>
  );
}
