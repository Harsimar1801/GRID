import { useEffect, useRef, useState } from "react";
import { FileArchive, UploadCloud, Play, LockKeyhole } from "lucide-react";
import {
  Cluster,
  Dataset,
  bytes,
  duration,
  message,
  request,
  useRead,
  title,
} from "./api";
import { Access, Empty, KeyValue } from "./ui";
import { Approval, display, profile, version } from "./runtimes";
import { Approvals } from "./approvals";
import { Create } from "./create";

type Adapter = {
  adapter: { name: string; version: number };
  category: string;
  enabled: boolean;
  environment: string;
  input_kind: string;
  output_kind: string;
};
type Catalog = {
  specification_version: number;
  categories: string[];
  adapters: Adapter[];
};
type Upload = {
  sha256: string;
  size_bytes: number;
  status: string;
  metadata?: {
    video_codec: string;
    audio_codec?: string;
    frames: number;
    width: number;
    height: number;
  };
  manifest?: { runtime: string; entry_point?: string; sources?: string[] };
};
const categories: Record<string, string> = {
  dataset: "Dataset processing",
  python: "Python",
  java: "Java",
  "c-cpp": "C / C++",
  "software-build": "Software build",
  video: "Video processing",
  scientific: "Scientific computing",
  render: "3D rendering",
};
const runtimeID = (d: Adapter) => d.adapter.name + ".v" + d.adapter.version;
export function Studio({ c, initial }: { c: Cluster; initial?: string }) {
  const catalog = useRead<Catalog>(
    c.token ? "/v1/workload-adapters" : "",
    c.token,
    c.manual,
    30000,
  );
  const runtimes = useRead<Approval[]>(
    c.token ? "/v1/runtimes" : "",
    c.token,
    c.manual,
    30000,
  );
  const [choice, set] = useState(""),
    [selected, pick] = useState(initial || "");
  if (!c.data) return <Access c={c} />;
  if (!catalog.data || !runtimes.data) {
    const error = catalog.error || runtimes.error;
    return (
      <Empty error={!!error} loading={!error}>
        {error || "Reading workload approvals…"}
      </Empty>
    );
  }
  const { adapters, categories: keys, specification_version: v } = catalog.data;
  if (v !== 1 || !keys.length)
    return (
      <Empty error>
        No supported workload catalog. Check the controller version.
      </Empty>
    );
  const category =
    choice ||
    adapters.find((d) => runtimeID(d) === selected)?.category ||
    adapters.find((d) => d.category !== "dataset" && d.enabled)?.category ||
    keys[0];
  const options = adapters.filter((d) => d.category === category);
  const d =
    options.find((x) => runtimeID(x) === selected) ||
    options.find((x) => x.enabled) ||
    options[0];
  const find = (x: Adapter) =>
    runtimes.data?.find((a) => a.runtime === runtimeID(x));
  const a = d && find(d);
  const signed = options.find(
    (x) => x.enabled && runtimeID(x) === "grid.cpu.v1",
  );
  const summary = signed && find(signed);
  const error = catalog.error || runtimes.error || c.error;
  return (
    <div className="stack">
      <section className="panel">
        <div className="formBody fields">
          <label>
            Workload category
            <select
              value={category}
              onChange={(e) => {
                set(e.target.value);
                pick("");
              }}
            >
              {keys.map((k) => (
                <option key={k} value={k}>
                  {categories[k] || title(k)}
                </option>
              ))}
            </select>
          </label>
          {category === "dataset" ? (
            <label>
              Runtime
              <select
                value={
                  selected === "grid.cpu.v1"
                    ? selected
                    : "dataset.predefined.v1"
                }
                onChange={(e) => pick(e.target.value)}
              >
                <option value="dataset.predefined.v1">
                  Managed dataset operations
                </option>
                {selected === "grid.cpu.v1" && !summary && (
                  <option disabled value="grid.cpu.v1">
                    Approval unavailable
                  </option>
                )}
                {summary && (
                  <option value="grid.cpu.v1">
                    Signed CSV summary · grid.cpu.v1
                  </option>
                )}
              </select>
            </label>
          ) : (
            <label>
              Runtime
              <select
                value={d ? runtimeID(d) : ""}
                onChange={(e) => pick(e.target.value)}
              >
                {options.map((x) => {
                  const r = find(x);
                  return (
                    <option key={runtimeID(x)} value={runtimeID(x)}>
                      {runtimeID(x)} ·{" "}
                      {r && x.enabled
                        ? display(profile(r)) + " " + version(r)
                        : "Not enabled"}
                    </option>
                  );
                })}
              </select>
            </label>
          )}
        </div>
      </section>
      {error && (
        <div role="alert" className="notice">
          {error} Submission paused.
        </div>
      )}
      {category === "dataset" ? (
        selected === "grid.cpu.v1" && !summary ? (
          <Empty error>
            Signed CSV approval unavailable. Select managed dataset operations
            to continue.
          </Empty>
        ) : (
          <Create
            key={selected}
            c={c}
            summary={
              selected === "grid.cpu.v1" ? summary?.project_sha256 : undefined
            }
            blocked={!!error}
          />
        )
      ) : (
        <RunForm
          key={category + selected + (a?.project_sha256 || "")}
          c={c}
          d={d}
          approval={d?.enabled ? a : undefined}
          blocked={!!error}
        />
      )}
    </div>
  );
}

function RunForm({
  c,
  d,
  approval: a,
  blocked,
}: {
  c: Cluster;
  d?: Adapter;
  approval?: Approval;
  blocked: boolean;
}) {
  const [receipt, save] = useState<Upload>(),
    [busy, setBusy] = useState(""),
    [error, warn] = useState(""),
    [uploadFailed, markFailed] = useState(false);
  const [dataset, choose] = useState(""),
    [priority, setPriority] = useState("0"),
    [entry, configure] = useState(""),
    [distribute, setDistribute] = useState(false);
  const attempt = useRef({ body: "", key: "" });
  const active = useRef<AbortController | null>(null);
  useEffect(() => () => active.current?.abort(), []);
  const video = d?.category === "video",
    render = d?.category === "render",
    native = d?.category === "c-cpp",
    scientific = d?.category === "scientific",
    python = d?.category === "python" && !a?.task_graph;
  const data = useRead<{ datasets: Dataset[] }>(
    python ? "/v1/datasets" : "",
    c.token,
    c.manual,
    30000,
  );
  const input = useRead<{ files?: { sha256: string }[]; size_bytes: number }>(
    python && dataset ? "/v1/datasets/" + dataset : "",
    c.token,
    c.manual,
    30000,
  );
  const graphOnly = !!a?.task_graph || !!a?.sweep;
  const canDistribute =
    !graphOnly &&
    (!!a?.science_shards || (!!a?.distributed && (video || native || render)));
  const executionMode =
    graphOnly || (canDistribute && distribute)
      ? video
        ? "auto"
        : "parallel"
      : "";
  const expected = video ? a?.input_sha256 : a?.package_sha256;
  const manifest = receipt?.manifest;
  const operation =
    typeof a?.operation === "string" ? a.operation : a?.operation?.kind;
  const ref = python ? dataset : expected || a?.project_sha256;
  const spec =
    a && d
      ? {
          version: 1,
          category: d.category,
          runtime: {
            adapter: d.adapter,
            project_sha256: a.project_sha256,
            compatibility: { environment: d.environment },
          },
          inputs: [
            { kind: a.task_graph ? "project-package" : d.input_kind, ref },
          ],
          outputs: [{ kind: d.output_kind }],
          priority: Number(priority),
          retry:
            executionMode !== ""
              ? { max_attempts: 3, side_effect_free: true }
              : { max_attempts: 1 },
          permissions: { network: false, host_filesystem: false },
        }
      : null;
  const problem =
    !a || !d
      ? render
        ? "Ask the controller and worker owners to approve a Blender scene and prepare its pinned runtime."
        : "Review Execution approval to request access or check the owner’s decision."
      : !a.cpu_percent || !a.ram_mib || !version(a)
        ? "Approval metadata unavailable. Update the controller."
        : receipt &&
            (expected !== receipt.sha256 ||
              (!video && manifest?.runtime !== profile(a)))
          ? "Upload does not match the approved package or runtime."
          : python && entry && entry !== manifest?.entry_point
            ? "Upload a matching ZIP to verify this entry point."
            : python && !dataset
              ? "Choose the approved input dataset."
              : python && !input.data
                ? "Waiting for dataset metadata…"
                : python &&
                    (input.data?.files?.length !== 1 ||
                      input.data.files[0].sha256 !== a.input_sha256 ||
                      input.data.size_bytes > 8 * 1024 * 1024)
                  ? "Dataset does not match the approved input."
                  : "";
  async function perform(
    label: string,
    work: (signal: AbortSignal) => Promise<void>,
  ) {
    if (active.current) return;
    const stop = new AbortController();
    active.current = stop;
    setBusy(label);
    warn("");
    try {
      await work(AbortSignal.any([stop.signal, AbortSignal.timeout(180000)]));
    } catch (e) {
      if (!stop.signal.aborted) warn(message(e));
    } finally {
      active.current = null;
      setBusy("");
    }
  }
  function upload(file: File) {
    save(undefined);
    markFailed(true);
    void perform("Uploading…", async (signal) => {
      if (file.size > (video ? 128 : 16) * 1048576)
        throw new Error(
          video ? "MP4 limit is 128 MiB." : "ZIP limit is 16 MiB.",
        );
      const result = await request(
        video ? "/v1/media" : "/v1/project-packages",
        c.token,
        {
          method: "POST",
          body: file,
          headers: { "Content-Type": video ? "video/mp4" : "application/zip" },
          signal,
        },
      );
      const r: Upload = await result.json();
      save(r);
      markFailed(false);
      if (python && !entry) configure(r.manifest?.entry_point || "");
    });
  }
  const disabled =
    blocked ||
    !!busy ||
    !!problem ||
    uploadFailed ||
    !!input.error ||
    !!data.error;
  return (
    <form
      onSubmit={(e) => {
        e.preventDefault();
        if (disabled || !spec) return;
        void perform("Submitting…", async (signal) => {
          const body = JSON.stringify(spec);
          const submission = executionMode + "\n" + body;
          if (attempt.current.body !== submission)
            attempt.current = { body: submission, key: crypto.randomUUID() };
          const result = await request(
            "/v1/workloads/specifications" +
              (executionMode ? "?execution=" + executionMode : ""),
            c.token,
            {
              method: "POST",
              headers: {
                "Content-Type": "application/json",
                "Idempotency-Key": attempt.current.key,
              },
              body,
              signal,
            },
          );
          const { job_id } = await result.json();
          if (!signal.aborted) {
            c.refresh();
            location.hash = "workloads/" + job_id + "/monitor";
          }
        });
      }}
    >
      <fieldset className="create" disabled={!!busy || blocked}>
        <section className="panel">
          <div className="panelHead">
            <h2>
              <FileArchive />{" "}
              {video
                ? "Media input"
                : d?.category === "scientific" || render
                  ? "Operation"
                  : "Project"}
            </h2>
            <a className="link" href="#runtimes">
              Runtime registry
            </a>
          </div>
          <div className="formBody">
            {d?.category !== "scientific" && !render && (!video || a) && (
              <>
                <label className="drop">
                  <UploadCloud />
                  {busy === "Uploading…"
                    ? busy
                    : video
                      ? "Upload approved MP4"
                      : "Upload project ZIP"}
                  <small>
                    {video
                      ? "MP4 up to 128 MiB"
                      : "Include grid.json · Up to 16 MiB"}
                  </small>
                  <input
                    type="file"
                    aria-label={
                      video ? "Upload approved MP4" : "Upload project ZIP"
                    }
                    accept={video ? ".mp4" : ".zip"}
                    onChange={(e) => {
                      const file = e.target.files?.[0];
                      if (file) upload(file);
                      e.target.value = "";
                    }}
                  />
                </label>
                {receipt ? (
                  <div className="stack">
                    <div className="between wrap">
                      <b>
                        {title(receipt.status)} · {bytes(receipt.size_bytes)}
                      </b>
                      <button
                        type="button"
                        onClick={() => {
                          save(undefined);
                          configure("");
                          warn("");
                        }}
                      >
                        Clear selection
                      </button>
                    </div>
                    <code>{receipt.sha256}</code>
                    {manifest && (
                      <details>
                        <summary>Review project manifest</summary>
                        <pre>{JSON.stringify(manifest, null, 2)}</pre>
                      </details>
                    )}
                    {manifest && (
                      <small>
                        {display(manifest.runtime)} ·{" "}
                        {manifest.entry_point || manifest.sources?.join(", ")}
                      </small>
                    )}
                  </div>
                ) : (
                  <small>
                    {video
                      ? "Use the stored approved video or upload it here."
                      : "Use the worker’s installed package or validate a ZIP against its approval. Uploads do not install code or change permissions."}
                  </small>
                )}
              </>
            )}
            {python && (
              <label>
                Entry point
                <input
                  placeholder="Use entry_point from approved grid.json"
                  value={entry}
                  onChange={(e) => configure(e.target.value)}
                  maxLength={240}
                />
                <small>
                  To specify a script, upload its ZIP. The path must match the
                  validated manifest.
                </small>
              </label>
            )}
            {a?.main_class && (
              <label>
                Main class
                <input value={a.main_class} readOnly />
              </label>
            )}
            {operation && (
              <label>
                Approved operation
                <input value={title(operation)} readOnly />
              </label>
            )}
            {python && (
              <label>
                Input dataset
                <select
                  value={dataset}
                  onChange={(e) => choose(e.target.value)}
                >
                  <option value="">
                    {!data.data
                      ? "Reading datasets…"
                      : data.data.datasets?.length
                        ? "Select dataset"
                        : "No managed datasets"}
                  </option>
                  {data.data?.datasets?.map((x) => (
                    <option key={x.id} value={x.id}>
                      {x.name} · {bytes(x.size_bytes)} · {x.id.slice(0, 8)}
                    </option>
                  ))}
                </select>
                <small>Input SHA-256</small>
                <code>{a?.input_sha256 || input.data?.files?.[0]?.sha256}</code>
              </label>
            )}
            {d && !render && (
              <Approvals
                c={c}
                category={d.category}
                adapter={runtimeID(d)}
                kind={manifest?.runtime}
                zip={
                  python && entry && entry !== manifest?.entry_point
                    ? undefined
                    : receipt?.sha256
                }
                input={
                  input.data?.files?.length === 1 &&
                  input.data.size_bytes <= 8 * 1024 * 1024
                    ? input.data.files[0].sha256
                    : undefined
                }
              />
            )}
            {a && (
              <>
                <h2>
                  <LockKeyhole /> Approved limits
                </h2>
                <div className="fields">
                  <label>
                    CPU cores
                    <input readOnly value={a.cpu_percent / 100} />
                  </label>
                  <label>
                    Memory (MiB)
                    <input readOnly value={a.ram_mib} />
                  </label>
                </div>
                <small>
                  Entry point and limits are pinned by the approval. Changes
                  require a new approval.
                </small>
              </>
            )}
            <label>
              Priority (0–100)
              <input
                type="number"
                min={0}
                max={100}
                required
                value={priority}
                onChange={(e) => setPriority(e.target.value)}
              />
            </label>
          </div>
        </section>
        <section className="panel">
          <div className="panelHead">
            <h2>Execution preview</h2>
          </div>
          <div className="padded">
            {a && spec && (
              <>
                <strong>
                  {display(profile(a))} {version(a)}
                </strong>
                <KeyValue
                  items={[
                    ["Environment", spec.runtime.compatibility.environment],
                    [
                      "Stages",
                      a.compile_timeout_seconds
                        ? a.run === false
                          ? "Compile"
                          : "Compile and run"
                        : operation || spec.category,
                    ],
                    [
                      "Time limit",
                      a.compile_timeout_seconds
                        ? duration(a.compile_timeout_seconds) +
                          (a.run === false
                            ? ""
                            : " + " + duration(a.run_timeout_seconds))
                        : duration(a.timeout_seconds),
                    ],
                    ...(video && receipt?.metadata
                      ? [
                          [
                            "Source video",
                            `${receipt.metadata.video_codec} · ${receipt.metadata.width} × ${receipt.metadata.height} · ${receipt.metadata.frames} frames${receipt.metadata.audio_codec ? " · " + receipt.metadata.audio_codec : ""}`,
                          ] as [string, string],
                        ]
                      : []),
                    ...(render && a.frames && a.frames_per_task
                      ? [
                          [
                            "Frames",
                            `${a.frames} total · ${a.frames_per_task} per task`,
                          ] as [string, string],
                        ]
                      : []),
                    ...(native && a.units?.length
                      ? [
                          ["Translation units", a.units.join(", ")] as [
                            string,
                            string,
                          ],
                        ]
                      : []),
                    ["Priority", priority],
                    ["Attempts per task", spec.retry.max_attempts],
                    ["Network / host access", "Disabled"],
                    ["Output", spec.outputs[0].kind],
                  ]}
                />
                <details>
                  <summary>Approval and request</summary>
                  <small>Image</small>
                  <code>{a.image}</code>
                  {expected && (
                    <>
                      <small>Expected SHA-256</small>
                      <code>{expected}</code>
                    </>
                  )}
                  <pre>{JSON.stringify(spec, null, 2)}</pre>
                </details>
              </>
            )}
            {problem && <p role="status">{problem}</p>}
            {(error || data.error || input.error) && (
              <div role="alert">{error || data.error || input.error}</div>
            )}
            {uploadFailed && !busy && (
              <button
                type="button"
                onClick={() => {
                  markFailed(false);
                  warn("");
                  configure("");
                }}
              >
                Discard failed upload
              </button>
            )}
            {a?.task_graph && (
              <details>
                <summary>Approved task graph</summary>
                <p>
                  {a.task_graph.aggregation === "sum" ? "Sum" : "Collect"}{" "}
                  terminal task values
                </p>
                <ul>
                  {a.task_graph.tasks.map((t) => (
                    <li key={t.id}>
                      {t.id}
                      {t.needs?.length
                        ? ` after ${t.needs.join(", ")}`
                        : ""} · {t.max_attempts} attempts
                      {t.output ? ` · ${t.output}` : ""}
                    </li>
                  ))}
                </ul>
              </details>
            )}
            {!!a?.science_shards && (
              <p>{a.science_shards} computations followed by aggregation.</p>
            )}
            {canDistribute && (
              <label>
                <input
                  type="checkbox"
                  checked={distribute}
                  onChange={(e) => setDistribute(e.target.checked)}
                />
                {video
                  ? "Distribute video when suitable"
                  : render
                    ? "Render frame ranges across workers"
                    : scientific
                      ? "Distribute numerical computations"
                      : "Compile translation units across workers"}
              </label>
            )}
            <button className="primary" disabled={disabled}>
              <Play />
              {busy || "Submit workload"}
            </button>
          </div>
        </section>
      </fieldset>
    </form>
  );
}
