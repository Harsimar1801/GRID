import { useEffect, useState } from "react";
import { bytes, Failure, message, request, time, title } from "./api";

type Entry = {
  seq: number;
  attempt: number;
  at?: string;
  kind: string;
  stage?: string;
  state?: string;
  worker?: string;
  text?: string;
  percent?: number;
  classification?: string;
  outcome?: string;
  exit_code?: number;
  cpu_usec?: number;
  memory_bytes?: number;
  elapsed_usec?: number;
};

function describe(e: Entry, previous?: Entry) {
  switch (e.kind) {
    case "usage": {
      const wall = (e.elapsed_usec ?? 0) - (previous?.elapsed_usec ?? 0);
      const cpu = (e.cpu_usec ?? 0) - (previous?.cpu_usec ?? 0);
      const rate =
        previous?.cpu_usec != null && e.cpu_usec != null && wall > 0 && cpu >= 0
          ? ((100 * cpu) / wall).toFixed(1) + "% of one CPU · "
          : "";
      return (
        rate +
        (e.cpu_usec == null ? "—" : (e.cpu_usec / 1000000).toFixed(3)) +
        " CPU s · " +
        bytes(e.memory_bytes) +
        " RAM"
      );
    }
    case "progress":
      return e.percent + "%";
    case "state":
      return title(e.state ?? "") + (e.worker ? " · " + e.worker : "");
    case "status":
      return title(e.text ?? "");
    case "failure":
      return title(e.classification ?? "") + " · " + title(e.outcome ?? "");
    case "exit":
      return "Exit code " + e.exit_code;
    default:
      return e.text;
  }
}

export function RuntimeLog({
  job,
  task,
  token,
}: {
  job: string;
  task: string;
  token: string;
}) {
  const [entries, set] = useState<Entry[]>([]);
  const [status, change] = useState("Connecting…");
  const [state, update] = useState("");
  const [error, warn] = useState("");
  const [pending, busy] = useState(false);
  const [filter, focus] = useState("");
  useEffect(() => {
    const stop = new AbortController();
    let cursor = 0,
      delay = 500,
      timer: ReturnType<typeof setTimeout>;
    async function listen() {
      const attempt = new AbortController();
      try {
        const res = await request(
          "/v1/jobs/" + job + "/tasks/" + task + "/events",
          token,
          {
            headers: { "Last-Event-ID": String(cursor) },
            signal: AbortSignal.any([stop.signal, attempt.signal]),
          },
        );
        const reader = res
          .body!.pipeThrough(new TextDecoderStream())
          .getReader();
        let buffer = "";
        while (!stop.signal.aborted) {
          const timeout = setTimeout(() => attempt.abort(), 16000);
          const result = await reader
            .read()
            .finally(() => clearTimeout(timeout));
          if (result.done || stop.signal.aborted) break;
          buffer += result.value;
          const frames = buffer.split("\n\n");
          buffer = frames.pop() || "";
          if (buffer.length > 16384) throw new Error("Invalid event");
          const rows: Entry[] = [];
          let ended = false;
          for (const frame of frames) {
            const match = /^id: (\d+)\nevent: (\w+)\ndata: (.+)$/.exec(frame);
            if (!match) continue;
            const seq = Number(match[1]),
              kind = match[2],
              data = JSON.parse(match[3]);
            if (kind === "snapshot" || kind === "end") {
              update(data.state);
              ended = kind === "end";
            } else if (seq > cursor) {
              if (kind === "gap")
                rows.push({
                  seq,
                  kind,
                  attempt: 0,
                  text:
                    "Events " +
                    data.from +
                    "–" +
                    data.to +
                    " no longer retained",
                });
              else if (kind === "execution") rows.push(data);
              cursor = seq;
            }
          }
          if (rows.length) set((old) => old.concat(rows).slice(-256));
          if (frames.length) {
            change(ended ? "Closed" : "Live");
            delay = 500;
          }
          if (ended) return;
        }
      } catch (e) {
        if (stop.signal.aborted) return;
        if (
          e instanceof Failure &&
          e.code >= 400 &&
          e.code < 500 &&
          e.code !== 429
        ) {
          set([]);
          update("");
          change(message(e));
          return;
        }
      } finally {
        attempt.abort();
      }
      if (!stop.signal.aborted) {
        change("Reconnecting…");
        timer = setTimeout(listen, delay);
        delay = Math.min(delay * 2, 8000);
      }
    }
    void listen();
    return () => {
      stop.abort();
      clearTimeout(timer);
    };
  }, [job, task, token]);

  async function cancel() {
    if (!window.confirm("Cancel this workload and stop its current attempt?"))
      return;
    busy(true);
    warn("");
    try {
      await request("/v1/jobs/" + job + "/cancel", token, {
        method: "POST",
        signal: AbortSignal.timeout(9000),
      });
    } catch (e) {
      warn(message(e));
      busy(false);
    }
  }
  const last = new Map<string, Entry>();
  const rows = entries.map((entry) => {
    const key = entry.attempt + "/" + entry.stage;
    const description = describe(entry, last.get(key));
    if (entry.kind === "usage") last.set(key, entry);
    return { ...entry, description };
  });
  const latestAttempt = rows.findLast((row) => row.attempt > 0)?.attempt;
  const latest = rows.filter((row) => row.attempt === latestAttempt);
  const sample = latest.findLast((row) => row.kind === "usage");
  const stages = Array.from(new Set(rows.map((e) => e.stage).filter(Boolean)));
  const selected = stages.includes(filter) ? filter : "";
  const visible = selected
    ? rows.filter((e) => e.stage === selected || !e.stage)
    : rows;
  return (
    <section className="stack" aria-label="Runtime events">
      <div className="between wrap">
        <h2>Execution monitor</h2>
        <strong role="status">
          {status}
          {state && " · " + title(state)}
        </strong>
        {["pending", "leased", "running", "retrying", "checkpointed"].includes(
          state,
        ) && (
          <button disabled={pending} onClick={cancel}>
            {pending ? "Cancelling…" : "Cancel workload"}
          </button>
        )}
      </div>
      {error && <div role="alert">{error}</div>}
      {latestAttempt != null && (
        <div className="statLine">
          <div>
            Attempt<b>{latestAttempt}</b>
            {latest.findLast((row) => row.worker)?.worker}
          </div>
          <div>
            Last reported stage
            <b>{latest.findLast((row) => row.stage)?.stage || "—"}</b>
            {latest.findLast((row) => row.kind === "progress")?.description}
          </div>
          <div>
            Last usage sample<b>{sample ? bytes(sample.memory_bytes) : "—"}</b>
            <small>
              {sample
                ? sample.description + " · " + time(sample.at)
                : "No resource sample"}
            </small>
          </div>
        </div>
      )}
      {!!stages.length && (
        <div className="tabs" aria-label="Filter stages">
          <button aria-pressed={!selected} onClick={() => focus("")}>
            All stages
          </button>
          {stages.map((stage) => (
            <button
              key={stage}
              aria-pressed={stage === selected}
              onClick={() => focus(stage!)}
            >
              {title(stage!)}
            </button>
          ))}
        </div>
      )}
      {entries.length === 0 ? (
        <p>
          {status === "Connecting…"
            ? "Opening execution stream…"
            : "No retained events yet."}
        </p>
      ) : (
        <div
          className="scroll"
          style={{ maxHeight: "32rem" }}
          tabIndex={0}
          aria-label="Recent events, newest first"
        >
          <table>
            <thead>
              <tr>
                <th>Sequence</th>
                <th>Time</th>
                <th>Attempt</th>
                <th>Stage</th>
                <th>Channel</th>
                <th>Latest first</th>
              </tr>
            </thead>
            <tbody>
              {visible.toReversed().map((e) => (
                <tr key={e.seq}>
                  <td>{e.seq}</td>
                  <td>{time(e.at)}</td>
                  <td>{e.attempt || "—"}</td>
                  <td>{e.stage || "—"}</td>
                  <td>{e.kind}</td>
                  <td>
                    <code
                      style={{
                        whiteSpace: "pre-wrap",
                        overflowWrap: "anywhere",
                      }}
                    >
                      {e.description}
                    </code>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
