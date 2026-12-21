import { useState } from "react";
import {
  Cluster,
  Worker,
  request,
  message,
  bytes,
  title,
  time,
  useRead,
} from "./api";
import { Access, Badge, Empty, KeyValue } from "./ui";

export type Approval = {
  runtime: string;
  project_sha256: string;
  package_sha256?: string;
  input_sha256?: string;
  image: string;
  compiler?: string;
  profile?: string;
  main_class?: string;
  run?: boolean;
  cpu_percent: number;
  ram_mib: number;
  timeout_seconds?: number;
  compile_timeout_seconds?: number;
  run_timeout_seconds?: number;
  python_version?: string;
  jdk_version?: string;
  compiler_version?: string;
  runtime_version?: string;
  tool_version?: string;
  ffmpeg_version?: string;
  blender_version?: string;
  units?: string[];
  science_shards?: number;
  sweep?: boolean;
  task_graph?: {
    aggregation: string;
    tasks: {
      id: string;
      needs?: string[];
      max_attempts: number;
      output?: string;
    }[];
  };
  frames?: number;
  frames_per_task?: number;
  distributed?: boolean;
  operation?: string | { kind: string };
};
export function version(a: Approval) {
  return (
    a.python_version ||
    a.jdk_version ||
    a.compiler_version ||
    a.runtime_version ||
    a.tool_version ||
    a.ffmpeg_version ||
    a.blender_version
  );
}
export function profile(a: Approval) {
  return (
    a.compiler ||
    a.profile ||
    (a.ffmpeg_version
      ? "ffmpeg"
      : a.blender_version
        ? "blender"
        : a.runtime.split(".")[1])
  );
}
const names: Record<string, string> = {
  python: "Python",
  java: "Java",
  ffmpeg: "FFmpeg",
  blender: "Blender",
  gcc: "GCC",
  clang: "Clang",
  scientific: "Scientific Python",
  cmake: "CMake",
  node: "Node.js",
};
export const display = (kind: string) => names[kind] || title(kind);
type Profile = { kind: string; image_id: string };
type Report = Profile & {
  status: string;
  version?: string;
  image_architecture?: string;
  ready_approval_sha256?: string;
  build_cached?: boolean;
  project_bytes?: number;
  dependency_count?: number;
};
type Inventory = {
  profiles: Report[];
  fresh: boolean;
  observed_at?: string;
  used_bytes: number;
  limit_bytes: number;
};
function useInventory(c: Cluster, w: Worker) {
  return useRead<Inventory>(
    c.token ? "/v1/workers/" + encodeURIComponent(w.id) + "/runtimes" : "",
    c.token,
    c.manual,
    30000,
  );
}
export function WorkerCapabilities({
  c,
  worker,
}: {
  c: Cluster;
  worker: Worker;
}) {
  const { data, error } = useInventory(c, worker);
  return (
    <section className="panel">
      <div className="panelHead">
        <h2>Worker capabilities</h2>
        <a className="link" href="#runtimes">
          Runtime registry
        </a>
      </div>
      {error ? (
        <Empty error>{error}</Empty>
      ) : !data ? (
        <Empty loading>Reading runtime inventory…</Empty>
      ) : !data.fresh ? (
        <Empty>
          {data.observed_at ? "Runtime report expired." : "No runtime report."}
        </Empty>
      ) : (
        <div className="padded">
          <KeyValue
            items={[
              [
                "Image storage",
                bytes(data.used_bytes) + " / " + bytes(data.limit_bytes),
              ],
              ["Reported", time(data.observed_at)],
            ]}
          />
          {data.profiles.map((p) => (
            <div key={p.kind}>
              <div className="between wrap">
                <strong>
                  {display(p.kind)} {p.version}
                </strong>
                <Badge state={p.status} />
              </div>
              <small>
                {p.image_architecture}{" "}
                {p.ready_approval_sha256
                  ? " · Project prepared · " +
                    bytes(p.project_bytes) +
                    " · " +
                    (p.dependency_count ?? 0) +
                    " dependencies"
                  : "No prepared invocation reported"}
                {p.build_cached ? " · Build cached" : ""}
              </small>
            </div>
          ))}
          {!data.profiles.length && <p>No approved profiles reported.</p>}
          <small>
            Runtime preparation does not grant execution. GPU information is for
            inventory only.
          </small>
        </div>
      )}
    </section>
  );
}
function Match({
  c,
  w,
  p,
  approval,
}: {
  c: Cluster;
  w: Worker;
  p: Profile;
  approval?: Approval;
}) {
  const { data, error } = useInventory(c, w);
  const report =
    !error && data?.fresh
      ? data.profiles.find(
          (r) => r.kind === p.kind && r.image_id === p.image_id,
        )
      : undefined;
  const match =
    !report || report.status !== "ready"
      ? "—"
      : !approval
        ? "No invocation"
        : report.version !== version(approval)
          ? "Version mismatch"
          : !w.hardware_profile?.cpu_architecture || !report.image_architecture
            ? "Architecture unknown"
            : w.hardware_profile.cpu_architecture !== report.image_architecture
              ? "Architecture mismatch"
              : report.ready_approval_sha256 !== approval.project_sha256
                ? "Approval not prepared"
                : "Profile matches";
  return (
    <tr>
      <td>
        <a className="link" href={"#workers/" + w.id}>
          {w.id}
        </a>
      </td>
      <td>
        <Badge state={w.health} />
      </td>
      <td>
        {error ? (
          <span role="alert">{error}</span>
        ) : !data ? (
          "Loading…"
        ) : !data.fresh ? (
          data.observed_at ? (
            "Expired"
          ) : (
            "No report"
          )
        ) : !report ? (
          "Not reported"
        ) : (
          <Badge state={report.status} />
        )}
      </td>
      <td>{report?.version || "—"}</td>
      <td>{report?.image_architecture || "—"}</td>
      <td>{match}</td>
      <td>{time(data?.observed_at)}</td>
    </tr>
  );
}
export function Registry({ c }: { c: Cluster }) {
  const approved = useRead<Profile[]>(
    c.token ? "/v1/runtime-profiles" : "",
    c.token,
    c.manual,
    30000,
  );
  const runtime = useRead<Approval[]>(
    c.token ? "/v1/runtimes" : "",
    c.token,
    c.manual,
    30000,
  );
  const [choice, set] = useState(""),
    [page, go] = useState(0),
    [query, filter] = useState("");
  if (!c.data) return <Access c={c} />;
  if (approved.error || runtime.error)
    return <Empty error>{approved.error || runtime.error}</Empty>;
  if (!approved.data || !runtime.data)
    return <Empty loading>Reading approved profiles…</Empty>;
  const p = approved.data.find((x) => x.kind === choice) ?? approved.data[0];
  if (!p)
    return (
      <section className="panel">
        <Empty>
          No runtime images approved. Pin a reviewed image below to begin.
        </Empty>
        <ProfileApproval c={c} pins={approved.data} />
      </section>
    );
  const approval = runtime.data.find(
    (a) => a.image === p.image_id && profile(a) === p.kind && version(a),
  );
  const workers = c.data.workers.filter((w) =>
    w.id.toLowerCase().includes(query.toLowerCase()),
  );
  const start =
    Math.min(page, Math.max(0, Math.ceil(workers.length / 10) - 1)) * 10;
  return (
    <section className="panel">
      <ProfileApproval c={c} pins={approved.data} />
      <div className="tabs">
        {approved.data.map((x) => (
          <button
            key={x.kind}
            onClick={() => set(x.kind)}
            aria-pressed={x === p}
          >
            {display(x.kind)}
          </button>
        ))}
      </div>
      <div className="padded">
        <div className="between wrap">
          <h2>
            {display(p.kind)} {approval ? version(approval) : ""}
          </h2>
          {approval ? (
            <a className="button" href={"#studio/" + approval.runtime}>
              Open in studio
            </a>
          ) : (
            <a
              className="button"
              href={
                "#studio/grid." +
                ({ gcc: "c", clang: "cpp", ffmpeg: "video", blender: "render" }[
                  p.kind
                ] ||
                  (["java", "scientific", "python"].includes(p.kind)
                    ? p.kind
                    : "build")) +
                ".v1"
              }
            >
              Request approval
            </a>
          )}
        </div>
        <code>{p.image_id}</code>
        <small>
          On the enrolled desktop, open Runtimes and choose Check requests.
          Confirm the exact image ID before preparation.
        </small>
        <div className="between wrap">
          <h2>Worker compatibility</h2>
          <input
            type="search"
            aria-label="Find worker"
            placeholder="Find worker"
            className="runtimeSearch"
            value={query}
            onChange={(e) => {
              filter(e.target.value);
              go(0);
            }}
          />
        </div>
        <small>
          Matches compare the image, version, worker architecture and prepared
          approval. The scheduler checks permission and free capacity at claim
          time.
        </small>
      </div>
      {workers.length ? (
        <div className="scroll">
          <table>
            <thead>
              <tr>
                {[
                  "Worker",
                  "Health",
                  "Preparation",
                  "Version",
                  "Image CPU",
                  "Invocation",
                  "Reported",
                ].map((k) => (
                  <th key={k}>{k}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {workers.slice(start, start + 10).map((w) => (
                <Match key={w.id} c={c} w={w} p={p} approval={approval} />
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <Empty>
          {query ? "No matching workers." : "No registered workers."}
        </Empty>
      )}
      {workers.length > 10 && (
        <div className="panelHead">
          <button disabled={!start} onClick={() => go(start / 10 - 1)}>
            Previous
          </button>
          {start + 1}–{Math.min(start + 10, workers.length)} of {workers.length}
          <button
            disabled={start + 10 >= workers.length}
            onClick={() => go(start / 10 + 1)}
          >
            Next
          </button>
        </div>
      )}
    </section>
  );
}

function ProfileApproval({ c, pins }: { c: Cluster; pins: Profile[] }) {
  const [kind, choose] = useState(""),
    [image, edit] = useState(""),
    [busy, wait] = useState(false),
    [error, fail] = useState("");
  const available = [
    "python",
    "gcc",
    "clang",
    "java",
    "ffmpeg",
    "blender",
    "scientific",
    "cmake",
    "maven",
    "gradle",
    "go",
    "node",
  ].filter((k) => !pins.some((p) => p.kind === k));
  if (!available.length) return null;
  async function approve() {
    if (
      !available.includes(kind) ||
      !/^sha256:[a-f0-9]{64}$/.test(image) ||
      !window.confirm(
        "Pin " +
          display(kind) +
          " to this reviewed image on the controller? Existing pins cannot be replaced here. Workers must confirm separately.\n" +
          image,
      )
    )
      return;
    wait(true);
    fail("");
    try {
      await request("/v1/runtime-profiles/approve", c.token, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ kind, image_id: image }),
      });
      choose("");
      edit("");
      c.refresh();
    } catch (e) {
      fail(message(e));
    } finally {
      wait(false);
    }
  }
  return (
    <details className="padded">
      <summary>Approve a runtime image</summary>
      <div className="stack">
        <p>
          Use the full Linux image ID from a trusted build. Check it
          independently with the worker owner. Tags and registry manifest
          digests cannot identify a local image configuration.
        </p>
        <label>
          Runtime profile
          <select value={kind} onChange={(e) => choose(e.target.value)}>
            <option value="">Choose profile</option>
            {available.map((k) => (
              <option value={k} key={k}>
                {display(k)}
              </option>
            ))}
          </select>
        </label>
        <label>
          Local image ID
          <input
            value={image}
            maxLength={71}
            placeholder="sha256:…"
            spellCheck={false}
            onChange={(e) => edit(e.target.value.trim())}
          />
        </label>
        {error && <p role="alert">{error}</p>}
        <button
          disabled={
            busy ||
            !available.includes(kind) ||
            !/^sha256:[a-f0-9]{64}$/.test(image)
          }
          onClick={approve}
        >
          Approve image pin
        </button>
      </div>
    </details>
  );
}
