import { useEffect, useRef, useState } from "react";
import { createRoot } from "react-dom/client";
import { invoke } from "@tauri-apps/api/core";
import {
  Activity,
  BatteryMedium,
  Boxes,
  Check,
  ChevronRight,
  CirclePower,
  Cpu,
  History,
  LayoutDashboard,
  LockKeyhole,
  MemoryStick,
  Pause,
  Play,
  Plug,
  Settings2,
  ShieldCheck,
  SlidersHorizontal,
  Square,
  Unplug,
  X,
} from "lucide-react";
import { Setup } from "./setup";
import { Device } from "./device";
import { Runtimes } from "./runtimes";
import {
  categories,
  clock,
  gib,
  status,
  type Category,
  type Snapshot,
  type Settings,
} from "./model";
import "@fontsource-variable/geist";
import "./style.css";

const pages = {
  Overview: LayoutDashboard,
  Contribution: SlidersHorizontal,
  Runtimes: Boxes,
  Activity: History,
  Connection: Plug,
};
type Page = keyof typeof pages;
function Chart({
  samples,
  label,
}: {
  samples: (number | null)[];
  label: string;
}) {
  const points = samples.flatMap((v, i) =>
    v == null
      ? []
      : [
          [
            (31 - samples.length + i) * 10,
            61 - Math.max(0, Math.min(100, v)) * 0.58,
          ],
        ],
  );
  const line = points.map((p) => p.join(",")).join(" ");
  const end = points.at(-1);
  return (
    <svg
      className="graph"
      viewBox="0 0 300 66"
      preserveAspectRatio="none"
      role="img"
      aria-label={label + " over the last minute"}
    >
      <defs>
        <linearGradient id={label} x1="0" x2="0" y1="0" y2="1">
          <stop stopColor="currentColor" stopOpacity=".26" />
          <stop offset="1" stopColor="currentColor" stopOpacity=".02" />
        </linearGradient>
      </defs>
      {[4, 23, 42, 61].map((y) => (
        <path
          key={y}
          d={`M0 ${y}h300`}
          stroke="#dce3ed"
          strokeDasharray={y === 61 ? "" : "3 4"}
        />
      ))}
      {end && (
        <>
          <polygon
            points={points[0][0] + ",61 " + line + " 300,61"}
            fill={"url(#" + label + ")"}
          />
          <polyline
            points={line}
            fill="none"
            stroke="currentColor"
            strokeLinejoin="round"
            strokeWidth="2"
            vectorEffect="non-scaling-stroke"
          />
          <circle cx={end[0]} cy={end[1]} r="3" fill="currentColor" />
        </>
      )}
    </svg>
  );
}

function Limits({ value }: { value: Settings }) {
  return (
    <div className="limits">
      <span>
        <Cpu />
        {value.cpu} CPU slot{value.cpu === 1 ? "" : "s"}
      </span>
      <span>
        <MemoryStick />
        {value.ram} MiB RAM
      </span>
      <span>
        <Boxes />
        {value.tasks} task{value.tasks === 1 ? "" : "s"} max
      </span>
    </div>
  );
}
function Editor({
  s,
  connection,
  submit,
  busy,
}: {
  s: Snapshot;
  connection: boolean;
  submit: (settings: Settings, enroll: boolean) => void;
  busy: boolean;
}) {
  const [v, set] = useState(s.settings);
  const num = (
    key: "cpu" | "ram" | "tasks" | "minimum" | "drain",
    name: string,
    min: number,
    max: number,
    unit: string,
  ) => (
    <label>
      {name}
      <span className="input">
        <input
          type="number"
          required
          min={min}
          max={max}
          value={Number.isNaN(v[key]) ? "" : v[key]}
          onChange={(e) => set({ ...v, [key]: e.target.valueAsNumber })}
        />
        <small>{unit}</small>
      </span>
    </label>
  );
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        submit(v, false);
      }}
    >
      <h1>{connection ? "Controller connection" : "Contribution limits"}</h1>
      {s.mode && <p role="status">Stop the worker to edit settings.</p>}
      <fieldset disabled={busy || !!s.mode}>
        {connection ? (
          <>
            <label>
              Controller address
              <input
                autoCapitalize="off"
                spellCheck={false}
                required
                maxLength={260}
                value={v.address}
                onChange={(e) => set({ ...v, address: e.target.value.trim() })}
              />
            </label>
            <h2>
              <LockKeyhole />
              Worker enrollment
            </h2>
            <p>
              Place the private bundle issued by your administrator in this
              folder. Enrollment verifies the certificate with the controller,
              then disconnects.
            </p>
            <code>{s.bundle}</code>
            <p>
              Required files include ca.pem, worker.pem and worker.key. Keep
              this folder private.
            </p>
            {s.worker && v.address === s.settings.address && (
              <p className="verified">
                <ShieldCheck />
                Enrolled as {s.worker}
              </p>
            )}
            <label>
              Trusted Docker image ID
              <input
                placeholder="sha256:…"
                spellCheck={false}
                maxLength={71}
                value={v.image}
                onChange={(e) => set({ ...v, image: e.target.value.trim() })}
              />
            </label>
            <p>
              Required to participate. Use the full ID of your locally built
              grid-lines:v1 image.
            </p>
          </>
        ) : (
          <>
            <p>
              Set the most this computer can contribute. GRID currently runs one
              container at a time with one CPU slot, even if your limits are
              higher.
            </p>
            <div className="fields">
              {num("cpu", "CPU slots", 1, 1024, "slots")}
              {num("ram", "Memory", 64, 4096, "MiB")}
              {num("tasks", "Concurrent tasks", 1, 1024, "tasks")}
            </div>
            <label className="check">
              <input
                type="checkbox"
                checked={!!v.share_gpu}
                onChange={(e) => set({ ...v, share_gpu: e.target.checked })}
              />
              Share GPU inventory during participation (CPU execution only)
            </label>
            <h2>
              <BatteryMedium />
              Battery settings
            </h2>
            <label className="check">
              <input
                type="checkbox"
                checked={v.charging}
                onChange={(e) => set({ ...v, charging: e.target.checked })}
              />
              Only participate while charging
            </label>
            <p>
              Charging-only mode blocks work if charging cannot be confirmed.
            </p>
            <div className="fields">
              {num("drain", "Stop accepting tasks at", 0, 100, "%")}
              {num("minimum", "Stop execution at", 0, 100, "%")}
            </div>
            <p>
              Use zero to disable a threshold. Draining lets work finish or
              reach a checkpoint. A hard stop cancels the current task.
            </p>
          </>
        )}
        <div className="actions">
          {connection && (
            <button
              className="primary"
              type="button"
              onClick={(event) => {
                if (event.currentTarget.form?.reportValidity()) submit(v, true);
              }}
            >
              <ShieldCheck />
              {s.worker ? "Enroll again" : "Enroll worker"}
            </button>
          )}
          <button className={connection ? "" : "primary"} value="save">
            <Check />
            Save settings
          </button>
        </div>
      </fieldset>
    </form>
  );
}
function App() {
  const [wizard, showWizard] = useState<boolean>();
  const [s, set] = useState<Snapshot>(),
    [page, go] = useState<Page>("Overview"),
    [busy, wait] = useState(false),
    [failure, fail] = useState(""),
    [offline, disconnect] = useState(false);
  const [history, record] = useState<Snapshot["hardware"][]>([]);
  const [category, selectCategory] = useState<Category>("");
  const dialog = useRef<HTMLDialogElement>(null);
  const seq = useRef(0);
  async function read(sample = false) {
    const id = ++seq.current;
    try {
      const data = await invoke<Snapshot>("snapshot");
      if (id !== seq.current) return;
      set(data);
      showWizard((previous) => previous ?? (!!data.windows && !data.worker));
      disconnect(false);
      if (sample) record((old) => [...old.slice(-30), data.hardware]);
    } catch {
      disconnect(true);
    }
  }
  useEffect(() => {
    void read(true);
    const timer = setInterval(() => void read(true), 2000);
    return () => clearInterval(timer);
  }, []);
  const downloading =
    s?.mode === "start" && s.connection === "starting" && !!s.inbox;
  useEffect(() => {
    if (!downloading) return;
    const timer = setInterval(() => void read(), 300);
    return () => clearInterval(timer);
  }, [downloading]);
  async function act(
    action: string,
    settings?: Settings,
    options: Record<string, string | boolean> = {},
  ) {
    wait(true);
    fail("");
    try {
      if (settings) await invoke("save", { settings });
      if (action !== "save")
        await invoke("control", {
          action,
          consent: action === "start" || action.startsWith("setup-"),
          ...options,
        });
      await read();
      if (settings && !action.startsWith("setup-") && page !== "Runtimes")
        go("Overview");
    } catch (err) {
      fail(
        typeof err === "string"
          ? err
          : "The local worker is unavailable. Check the installation.",
      );
    } finally {
      wait(false);
    }
  }
  if (!s)
    return (
      <main role="status">
        {offline
          ? "Open GRID Worker from the desktop application to connect to the local agent."
          : "Reading local profile…"}
      </main>
    );
  const h = s.hardware,
    connected = s.connection === "registered",
    running = s.mode === "start",
    needsSetup = !s.worker || !s.settings.image;
  const notice = offline
    ? "Local status unavailable. The agent may still be running. Close GRID to stop it."
    : failure || s.error;
  const stop = (
    <button disabled={busy || s.stopping} onClick={() => act("stop")}>
      <Square />
      Stop
    </button>
  );
  const change = (p: Page) => {
    showWizard(false);
    go(p);
    fail("");
  };
  const description = s.task
    ? s.stopping
      ? "Stopping execution and cleaning up."
      : s.paused
        ? "Pausing after the current batch or task."
        : s.task.operation + " • " + s.task.id.slice(0, 8)
    : s.mode === "enroll"
      ? "Verifying your worker certificate…"
      : running
        ? s.paused
          ? "New tasks are blocked. Your worker stays connected."
          : !connected
            ? "Waiting for the controller."
            : s.power === "RESTRICTED" || s.power === "DRAINING"
              ? "Your battery settings are blocking new work."
              : s.category
                ? "Waiting for an eligible task."
                : "Waiting for an eligible dataset task."
        : !s.worker
          ? "Enroll this computer to contribute to your cluster."
          : !s.settings.image
            ? "Pin your trusted image to enable participation."
            : "This computer is not accepting remote tasks.";
  return (
    <>
      <header>
        <div className="brand">
          <i>
            {Array.from({ length: 9 }, (_, i) => (
              <b key={i} />
            ))}
          </i>
          GRID <span>Worker</span>
        </div>
        <button
          className={"connection " + (connected && !offline ? "online" : "")}
          onClick={() => change("Connection")}
        >
          {connected && !offline ? <Plug /> : <Unplug />}
          {offline
            ? "Unknown"
            : connected
              ? "Connected"
              : s.mode
                ? s.connection
                : "Disconnected"}
          <ChevronRight />
        </button>
      </header>
      <nav>
        {Object.entries(pages).map(([key, Icon]) => (
          <button
            key={key}
            aria-current={page === key ? "page" : undefined}
            onClick={() => change(key as Page)}
          >
            <Icon />
            {key}
          </button>
        ))}
      </nav>
      <main>
        {notice && (
          <p className="error" role="alert">
            {notice}
          </p>
        )}
        {page !== "Overview" && s.mode && (
          <div className="banner">
            <strong role="status">{status(s)}</strong>
            {stop}
          </div>
        )}
        {wizard ? (
          <Setup
            s={s}
            disabled={busy || offline}
            act={act}
            close={() => change("Overview")}
            limits={() => change("Contribution")}
          />
        ) : page === "Overview" ? (
          <>
            <section className={"hero " + (s.task ? "working" : "")}>
              <div>
                <h1 role="status">
                  {offline ? "Status unavailable" : status(s)}
                </h1>
                <p>
                  {offline
                    ? "Check the GRID Worker window or tray."
                    : description}
                </p>
                <div className="actions">
                  {!s.mode && !needsSetup && s.windows && (
                    <button
                      disabled={busy || offline}
                      title="Share telemetry and run dataset tasks until Stop or Quit"
                      onClick={() => void act("start")}
                    >
                      Allow datasets &amp; start
                    </button>
                  )}
                  {s.mode ? (
                    <>
                      {running && (
                        <button
                          className="primary"
                          disabled={busy || s.stopping || offline}
                          onClick={() => act(s.paused ? "resume" : "pause")}
                        >
                          {s.paused ? <Play /> : <Pause />}
                          {s.paused ? "Resume" : "Pause"}
                        </button>
                      )}
                      {stop}
                    </>
                  ) : (
                    <button
                      className="primary"
                      disabled={busy || offline}
                      onClick={() => {
                        if (needsSetup)
                          s.windows ? showWizard(true) : change("Connection");
                        else {
                          selectCategory("");
                          dialog.current?.showModal();
                        }
                      }}
                    >
                      {needsSetup ? <Plug /> : <CirclePower />}
                      {!s.worker
                        ? "Set up worker"
                        : !s.settings.image
                          ? "Configure image"
                          : s.windows
                            ? "More options"
                            : "Start participation"}
                    </button>
                  )}
                </div>
              </div>
              <Device active={!!s.task} />
            </section>
            {s.windows && !s.mode && !needsSetup && (
              <p>
                Starting shares telemetry with {s.settings.address} and accepts
                work within your limits until Stop or Quit.
              </p>
            )}
            <div className="heading">
              <h2>System usage</h2>
              <small>
                <Activity />
                {offline ? "Last known usage" : "Live on this computer"}
              </small>
            </div>
            <section className="monitor">
              <article>
                <h3>
                  <Cpu />
                  CPU
                </h3>
                <strong>{h.cpu == null ? "—" : Math.round(h.cpu) + "%"}</strong>
                <p title={h.model || ""}>
                  {h.model || h.cores + " logical processors"}
                </p>
                <Chart label="CPU" samples={history.map((x) => x.cpu)} />
              </article>
              <article>
                <h3>
                  <MemoryStick />
                  Memory
                </h3>
                <strong>
                  {h.total ? gib(h.used) : "—"}{" "}
                  <span> / {h.total ? gib(h.total) : "—"} GiB</span>
                </strong>
                <p>
                  {h.total
                    ? Math.round((h.used / h.total) * 100) + "% in use"
                    : "Unavailable"}
                </p>
                <Chart
                  label="RAM"
                  samples={history.map((x) =>
                    x.total ? (100 * x.used) / x.total : null,
                  )}
                />
              </article>
            </section>
            <div className="heading">
              <h2>Contribution limits</h2>
              {s.windows && (
                <button
                  disabled={busy || !!s.mode}
                  onClick={() => showWizard(true)}
                >
                  Setup &amp; startup
                </button>
              )}
              <button onClick={() => change("Contribution")}>
                <Settings2 />
                Configure
              </button>
            </div>
            <section className="panel">
              <Limits value={s.settings} />
              <footer>
                <BatteryMedium />
                {s.battery == null
                  ? "Battery level unavailable"
                  : s.battery + "% battery"}
                {s.charging != null &&
                  (s.charging ? " • Charging" : " • Not charging")}
                <span>
                  {s.settings.charging ? "Charging only" : "Any power source"}
                </span>
              </footer>
            </section>
            {s.task && (
              <section className="banner">
                <Boxes />
                <div>
                  {s.task.operation} since {clock(s.task.started)}
                  <code>{s.task.id}</code>
                  {s.task.usage && (
                    <small>
                      {s.task.usage.stage} ·{" "}
                      {s.task.usage.cpu_usec == null
                        ? "CPU unavailable"
                        : (s.task.usage.cpu_usec / 1e6).toFixed(2) +
                          " CPU s"}{" "}
                      ·{" "}
                      {s.task.usage.memory_bytes == null
                        ? "RAM unavailable"
                        : (s.task.usage.memory_bytes / 2 ** 20).toFixed(1) +
                          " MiB RAM"}
                    </small>
                  )}
                </div>
                <button
                  disabled={busy || offline || s.stopping}
                  onClick={() => {
                    if (
                      s.task &&
                      window.confirm(
                        "Stop this worker and cancel its local attempt? The controller may reassign the task.",
                      )
                    )
                      void act("cancel-task", undefined, { task: s.task.id });
                  }}
                >
                  Cancel local work
                </button>
              </section>
            )}
          </>
        ) : page === "Activity" ? (
          <section className="activity">
            <h1>Execution log</h1>
            <h2>Recent attempts</h2>
            {!s.history?.length && <p>No completed local attempts recorded.</p>}
            {s.history?.map((run, i) => (
              <div className="event" key={run.id + run.started + i}>
                <time>
                  {run.started && new Date(run.started).toLocaleString()}
                </time>
                <strong>{run.operation}</strong>
                <span>{run.outcome}</span>
                <small title={run.id}>{run.id.slice(0, 8)}</small>
              </div>
            ))}
            <h2>Session events</h2>
            <p>Worker and task events from this session. Newest first.</p>
            {!s.logs.length ? (
              <p className="empty">
                No activity yet. Enroll or start the worker to see events here.
              </p>
            ) : (
              s.logs.map((l, i) => (
                <div className="event" key={i}>
                  <time>{l.time && clock(l.time)}</time>
                  <strong>{l.message}</strong>
                  <span>{l.detail}</span>
                  <small title={l.task}>{l.task.slice(0, 8)}</small>
                </div>
              ))
            )}
          </section>
        ) : page === "Runtimes" ? (
          <Runtimes
            snapshot={s}
            disabled={busy || offline}
            save={(settings) => void act("save", settings)}
            operate={(action, kind, imageId, category) =>
              void act(action, undefined, {
                kind: kind || "",
                imageId: imageId || "",
                consent:
                  action !== "runtime-status" && action !== "runtime-inbox",
                category: category || "",
              })
            }
            revoke={() => void act("stop")}
          />
        ) : (
          <Editor
            key={page}
            s={s}
            connection={page === "Connection"}
            submit={(v, enroll) => act(enroll ? "enroll" : "save", v)}
            busy={busy}
          />
        )}
      </main>
      <dialog ref={dialog} aria-labelledby="consent">
        <button aria-label="Close" onClick={() => dialog.current?.close()}>
          <X />
        </button>
        <h2 id="consent">Start participation?</h2>
        <p>
          Allow {s.settings.address} to receive hardware telemetry and assign
          isolated dataset tasks to {s.worker} until you stop or quit GRID.
        </p>
        <label>
          Additional workload category
          <select
            value={category}
            onChange={(event) => selectCategory(event.target.value as Category)}
          >
            {Object.entries(categories).map(([key, label]) => (
              <option key={key} value={key}>
                {key ? label : "None · datasets only"}
              </option>
            ))}
          </select>
        </label>
        {category && (
          <p>
            Also allow {categories[category]} tasks from the installed local
            approval for this session.
          </p>
        )}
        <Limits value={s.settings} />
        <p>
          GRID runs at most one task on one CPU slot. The RAM limit applies to
          the container. Docker and the worker also use host memory.
        </p>
        <p>
          Closing the app stops the worker. Participation stays off on the next
          launch.
        </p>
        <div className="actions">
          <button autoFocus onClick={() => dialog.current?.close()}>
            Cancel
          </button>
          <button
            className="primary"
            disabled={busy || offline || !!s.mode}
            onClick={() => {
              dialog.current?.close();
              void act("start", undefined, { category });
            }}
          >
            Allow and start
          </button>
        </div>
      </dialog>
    </>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
