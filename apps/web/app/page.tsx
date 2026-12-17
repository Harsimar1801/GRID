"use client";
import { useState, useEffect, useSyncExternalStore } from "react";
import {
  LayoutDashboard,
  PanelsTopLeft,
  Boxes,
  Layers3,
  Network,
  Server,
  ChartNoAxesCombined,
  Timer,
  Settings2,
  BookOpen,
  PanelLeft,
  ChevronRight,
  Plus,
  RefreshCw,
  Search,
  Box,
  ArrowUpRight,
  KeyRound,
  Unplug,
  ChevronsUpDown,
  Command,
  X,
} from "lucide-react";
import { base, Cluster, useCluster, get, message } from "./api";
import { Badge, Modal, id } from "./ui";
import { Overview, Jobs, Details, jobName } from "./workloads";
import { Topology, Workers } from "./network";
import { Create } from "./create";
import { Scheduler, Benchmarks } from "./insights";
import { Studio } from "./studio";
import { Registry } from "./runtimes";

const pages = [
  ["overview", "Overview", LayoutDashboard],
  ["workloads", "Workloads", Layers3],
  ["topology", "Network topology", Network],
  ["workers", "Workers", Server],
  ["studio", "Workload studio", PanelsTopLeft],
  ["runtimes", "Runtime registry", Boxes],
  ["scheduler", "Scheduler insights", ChartNoAxesCombined],
  ["benchmarks", "Benchmarks", Timer],
  ["create", "Create workload", Plus],
] as const;
const subscribe = (fn: () => void) => {
  window.addEventListener("hashchange", fn);
  return () => window.removeEventListener("hashchange", fn);
};
const route = () => window.location.hash.slice(1);
export default function Page() {
  const [session, set] = useState({ token: "", version: 0 });
  return (
    <Shell
      key={session.version}
      token={session.token}
      login={(token) =>
        set((old) => ({ token, version: old.version + (old.token ? 1 : 0) }))
      }
    />
  );
}
function Shell({
  token,
  login,
}: {
  token: string;
  login: (s: string) => void;
}) {
  const hash = useSyncExternalStore(subscribe, route, () => "");
  const [key, arg] = hash.split("/");
  const [active, label] = pages.find((x) => x[0] === key) ?? pages[0];
  const job =
    active === "workloads" &&
    /^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$/.test(arg || "")
      ? arg
      : "";
  const [modal, show] = useState("");
  const [collapsed, toggle] = useState(false);
  const [menu, open] = useState(false);
  const c = { ...useCluster(token, job), connect: () => show("connection") };
  useEffect(() => {
    const listen = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        show("search");
      }
      if (e.key === "Escape") open(false);
    };
    window.addEventListener("keydown", listen);
    return () => window.removeEventListener("keydown", listen);
  }, []);
  useEffect(() => {
    window.scrollTo(0, 0);
    document.title =
      (job
        ? "Workload details"
        : active === "overview"
          ? "Cluster overview"
          : label) + " · GRID";
  }, [hash, job, label, active]);
  const close = () => show("");
  const navigation = pages.slice(0, -1).map(([k, name, Icon]) => (
    <a
      key={k}
      href={"#" + k}
      title={name}
      aria-label={name}
      aria-current={active === k ? "page" : undefined}
      onClick={() => open(false)}
    >
      <Icon />
      <span>{name}</span>
    </a>
  ));
  return (
    <div
      className={
        "shell" + (collapsed ? " collapsed" : "") + (menu ? " open" : "")
      }
    >
      <a
        href="#main"
        onClick={(e) => {
          e.preventDefault();
          document.getElementById("main")?.focus();
        }}
        className="skip"
      >
        Skip to content
      </a>
      {menu && (
        <button
          aria-label="Dismiss navigation"
          className="cover"
          onClick={() => open(false)}
        />
      )}
      <aside>
        <div className="brand">
          <svg
            viewBox="0 0 32 32"
            width="31"
            height="31"
            aria-hidden="true"
            fill="currentColor"
          >
            <path d="M16 0 30 8 16 16 2 8z" />
            <path d="m2 16 5-3 9 5 9-5 5 3-14 8z" />
            <path d="m2 24 5-3 9 5 9-5 5 3-14 8z" />
          </svg>
          <strong>GRID</strong>
          <button
            aria-label="Close navigation"
            className="mobile icon ghost"
            onClick={() => open(false)}
          >
            <X />
          </button>
        </div>
        <button
          className="clusterBtn"
          title="Controller settings"
          onClick={c.connect}
        >
          <span className="box">
            <Box />
          </span>
          <span>
            Local cluster<small>127.0.0.1:55052</small>
          </span>
          <ChevronsUpDown />
        </button>
        <nav aria-label="Main navigation">
          <h3>Cluster</h3>
          {navigation.slice(0, 6)}
          <h3>Performance</h3>
          {navigation.slice(6)}
        </nav>
        <nav className="bottom" aria-label="Console tools">
          <button
            onClick={() => show("help")}
            aria-label="Console guide"
            title="Console guide"
          >
            <BookOpen />
            <span>Console guide</span>
          </button>
          <button onClick={c.connect} aria-label="Settings" title="Settings">
            <Settings2 />
            <span>Settings</span>
          </button>
        </nav>
        <div className="identity">
          <span className="avatar">
            <KeyRound />
          </span>
          <span>
            {token ? "Operator" : "Viewer"}
            <small>{token ? "Session access" : "Read-only access"}</small>
          </span>
        </div>
      </aside>
      <div className="workspace">
        <header>
          <button
            aria-label="Toggle navigation"
            className="icon ghost"
            onClick={() =>
              matchMedia("(max-width: 820px)").matches
                ? open(!menu)
                : toggle(!collapsed)
            }
          >
            <PanelLeft />
          </button>
          <div className="crumb">
            <span>Console</span>
            <ChevronRight />
            <a href={"#" + active}>{label}</a>
            {job && (
              <>
                <ChevronRight />
                <code>{id(job)}</code>
              </>
            )}
          </div>
          <button
            className="globalSearch"
            aria-label="Search console"
            onClick={() => show("search")}
          >
            <Search />
            <span>Search</span>
            <kbd>
              <Command />K
            </kbd>
          </button>
          <button
            onClick={c.connect}
            className="connection"
            aria-label={"Controller · " + c.status}
          >
            <Badge state={c.status} />
          </button>
        </header>
        <main id="main" tabIndex={-1}>
          <div className="pageTop">
            <h1>
              {job
                ? "Workload details"
                : active === "overview"
                  ? "Cluster overview"
                  : label}
            </h1>
            <div className="tools">
              {active !== "create" && (
                <button
                  className="icon"
                  title="Refresh"
                  aria-label="Refresh"
                  onClick={c.refresh}
                >
                  <RefreshCw className={c.loading ? "spin" : ""} />
                </button>
              )}
              {["overview", "workloads"].includes(active) && (
                <a className="button primary" href="#create">
                  <Plus />
                  Create workload
                </a>
              )}
            </div>
          </div>
          {c.error && (
            <div className="notice" role="status">
              <Unplug />
              <span>
                {c.error}{" "}
                {c.data || c.jobs.length
                  ? "Showing the last snapshot."
                  : "Retrying automatically."}
              </span>
              <button onClick={c.connect}>Connection settings</button>
            </div>
          )}
          {!token && !c.error && c.status === "Read only" && (
            <div className="notice info">
              Viewing the public workload feed.
              <button onClick={c.connect}>Connect as operator</button>
            </div>
          )}
          {active === "overview" ? (
            <Overview c={c} />
          ) : active === "workloads" ? (
            job ? (
              <Details key={hash} job={job} c={c} view={hash.split("/")[2]} />
            ) : (
              <Jobs c={c} />
            )
          ) : active === "topology" ? (
            <Topology c={c} />
          ) : active === "workers" ? (
            <Workers key={hash} c={c} focus={arg} />
          ) : active === "studio" ? (
            <Studio key={hash} c={c} initial={arg} />
          ) : active === "runtimes" ? (
            <Registry c={c} />
          ) : active === "create" ? (
            <Create c={c} />
          ) : active === "scheduler" ? (
            <Scheduler c={c} />
          ) : (
            <Benchmarks c={c} />
          )}
        </main>
      </div>
      {modal === "connection" && (
        <Connection c={c} login={login} close={close} />
      )}
      {modal === "search" && <SearchDialog c={c} close={close} />}
      {modal === "help" && (
        <Modal name="Console guide" close={close}>
          <p>
            Start the local GRID controller with its database and object store
            running.
          </p>
          <pre>go run ./cmd/controller</pre>
          <p>
            Use the operator token from <code>.grid/operator.token</code> to
            inspect the cluster or submit work. This console only connects to{" "}
            {base}.
          </p>
          <p>
            Register an opted-in worker with a pinned GRID image before running
            a dataset workload. A queued job can wait for compatible capacity.
          </p>
          <p>
            Check Runtime registry for prepared images. Workload studio submits
            approved projects. Open a workload to monitor its execution and
            download artifacts.
          </p>
          <p>Press Ctrl or ⌘ + K to find a worker, job or page.</p>
          <button onClick={c.connect}>Connection settings</button>
        </Modal>
      )}
    </div>
  );
}
function Connection({
  c,
  login,
  close,
}: {
  c: Cluster;
  login: (t: string) => void;
  close: () => void;
}) {
  const [error, set] = useState(""),
    [pending, busy] = useState(false);
  return (
    <Modal name="Controller settings" close={close}>
      <div className="between">
        <code>{base}</code>
        <Badge state={c.status} />
      </div>
      {c.data && (
        <p>
          Cluster <code>{c.data.id}</code>
        </p>
      )}
      <form
        onSubmit={async (e) => {
          e.preventDefault();
          const form = e.currentTarget;
          const value = String(new FormData(form).get("token")).trim();
          if (!value) return;
          busy(true);
          set("");
          try {
            await get<{ id: string }>("/v1/cluster", value);
            if (form.isConnected) {
              close();
              login(value);
            }
          } catch (err) {
            set(message(err));
          } finally {
            busy(false);
          }
        }}
      >
        <label>
          Operator token
          <input
            name="token"
            placeholder="Paste token"
            type="password"
            autoComplete="off"
            required
          />
        </label>
        <p>
          Use the token from <code>.grid/operator.token</code>. It stays in
          memory until you disconnect or reload this tab.
        </p>
        {error && <p role="alert">{error}</p>}
        <div className="tools">
          {c.token && (
            <button type="button" onClick={() => login("")}>
              Disconnect
            </button>
          )}
          <button className="primary" disabled={pending}>
            {pending ? "Connecting…" : "Connect"}
          </button>
        </div>
      </form>
    </Modal>
  );
}
function SearchDialog({ c, close }: { c: Cluster; close: () => void }) {
  const [q, set] = useState("");
  const items = [
    ...pages.map(([key, name]) => [key, name]),
    ...c.jobs.map((j) => ["workloads/" + j.id, jobName(j) + " · " + id(j.id)]),
    ...(c.data?.workers || []).map((w) => ["workers/" + w.id, w.id]),
  ];
  const hits = items
    .filter((x) => x.join(" ").toLowerCase().includes(q.toLowerCase()))
    .slice(0, 25);
  return (
    <Modal name="Search console" close={close}>
      <input
        autoFocus
        aria-label="Search pages, workloads and workers"
        placeholder="Find a page, workload or worker"
        value={q}
        onChange={(e) => set(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && hits.length) {
            location.hash = hits[0][0];
            close();
          }
        }}
      />
      <div className="hits">
        {hits.map(([key, name]) => (
          <a key={key} href={"#" + key} onClick={close}>
            {name}
            <ArrowUpRight />
          </a>
        ))}
        {!hits.length && <p>No matching items</p>}
      </div>
    </Modal>
  );
}
