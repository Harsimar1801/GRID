import { useState } from "react";
import { Cluster, request, message, useRead, title } from "./api";
import { display } from "./runtimes";

type Pin = { kind: string; image_id: string };
type Row = {
  id: string;
  category: string;
  worker: string;
  digest: string;
  status: string;
  requested: string;
  decided?: string;
  revoked?: string;
  manifest?: unknown;
  config?: unknown;
};
const endpoint = "/v1/approval-requests";
const groups: Record<string, string[]> = {
  java: ["java"],
  python: ["python"],
  native: ["gcc", "clang"],
  video: ["ffmpeg"],
  scientific: ["scientific"],
  build: ["cmake", "maven", "gradle", "go", "node"],
};
const versions: Record<string, string> = {
  java: "jdk_version",
  python: "python_version",
  native: "compiler_version",
  build: "tool_version",
  video: "ffmpeg_version",
  scientific: "runtime_version",
};
const numbers = (s: string) => s.trim().split(/[ ,]+/).map(Number);
const matrix = (s: string) => s.trim().split("\n").map(numbers);
function operation(op: string, a: string, b: string) {
  switch (op) {
    case "multiply":
      return { multiply: { left: matrix(a), right: matrix(b) } };
    case "statistics":
      return { statistics: { values: numbers(a) } };
    case "solve":
      return { solve: { matrix: matrix(a), rhs: numbers(b) } };
    case "monte_carlo":
      return { monte_carlo: { samples: Number(a), seed: Number(b) } };
    case "integrate":
      return { integrate: { function: a, bounds: numbers(b) } };
    case "optimize":
      return { optimize: { coefficients: numbers(a), bounds: numbers(b) } };
    case "resize":
      return { kind: op, width: Number(a), height: Number(b) };
    case "convert":
      return { kind: op, format: a };
    case "compress":
      return { kind: op, crf: Number(a) };
    case "frames":
      return { kind: op, count: Number(a), every_n_frames: Number(b) };
    case "thumbnail":
      return { kind: op, at_ms: Number(a) };
    default:
      return { kind: op };
  }
}
const fields: Record<string, string[]> = {
  multiply: ["Left matrix", "Right matrix"],
  solve: ["Matrix", "Right-hand vector"],
  statistics: ["Values"],
  monte_carlo: ["Samples", "Seed"],
  integrate: ["Function (sin, square or gaussian)", "Bounds"],
  optimize: ["Three quadratic coefficients", "Bounds"],
  resize: ["Width", "Height"],
  convert: ["Format (webm or mkv)"],
  audio: [],
  compress: ["CRF (18–40)"],
  frames: ["Frame count", "Every N frames"],
  thumbnail: ["Offset in ms"],
};
export function Approvals({
  c,
  category,
  adapter,
  kind,
  zip,
  input,
}: {
  c: Cluster;
  category: string;
  adapter: string;
  kind?: string;
  zip?: string;
  input?: string;
}) {
  const group =
    category === "c-cpp"
      ? "native"
      : category === "software-build"
        ? "build"
        : category;
  const { data, error } = useRead<{ profiles: Pin[]; requests: Row[] }>(
    endpoint,
    c.token,
    c.manual,
    7000,
  );
  const [who, setWho] = useState(""),
    [ver, setVer] = useState(""),
    [cpu, setCPU] = useState(50),
    [ram, setRAM] = useState(512),
    [main, setMain] = useState("Main"),
    [busy, setBusy] = useState(false),
    [notice, setNotice] = useState(""),
    [failure, fail] = useState(""),
    [media, hash] = useState("");
  const science = group === "scientific",
    video = group === "video",
    native = group === "native";
  const [op, choose] = useState(science ? "multiply" : "convert"),
    [a, left] = useState(""),
    [b, right] = useState("");
  const worker = c.data?.workers.find((w) => w.id === who);
  const inventory = useRead<{
    fresh: boolean;
    profiles: (Pin & { version?: string; status: string })[];
  }>(
    worker ? "/v1/workers/" + encodeURIComponent(worker.id) + "/runtimes" : "",
    c.token,
    c.manual,
    30000,
  );
  if (!groups[group]) return null;
  if (error || !data)
    return (
      <small>
        {error
          ? "Approval service unavailable. Check the controller version and connection."
          : "Reading execution requests…"}
      </small>
    );
  const rows = data.requests.filter((r) => r.category === group);
  const active = rows.find((r) =>
    ["pending", "approved", "configured"].includes(r.status),
  );
  const pin = data.profiles.find(
    (p) => groups[group].includes(p.kind) && (!kind || kind === p.kind),
  );
  const observed =
    inventory.data?.fresh &&
    inventory.data.profiles.find(
      (p) => p.kind === pin?.kind && p.image_id === pin?.image_id,
    );
  const runtime = ver || (observed && observed.version) || "";
  const config = {
    worker: who,
    image_id: pin?.image_id,
    [versions[group]]: runtime,
    cpu_percent: cpu,
    ram_mib: ram,
    ...(!video && !science ? { package_sha256: zip } : {}),
    ...(native || group === "java"
      ? { compile_timeout_seconds: 60, run_timeout_seconds: 60 }
      : { timeout_seconds: 60 }),
    ...(native
      ? {
          compiler: kind,
          adapter,
          standard: adapter === "grid.c.v1" ? "c17" : "c++17",
          flags: [],
          run: true,
        }
      : {}),
    ...(group === "java" ? { main_class: main, heap_mib: 64 } : {}),
    ...(group === "python" ? { args: [], input_sha256: input } : {}),
    ...(group === "build" ? { profile: kind } : {}),
    ...(video ? { input_sha256: media } : {}),
    ...(video || science ? { operation: operation(op, a, b) } : {}),
  };
  const issue = !pin
    ? "No matching image pin. Ask the cluster administrator to provision a reviewed profile for this runtime."
    : !science && !video && (!zip || !kind)
      ? "Upload a project ZIP above to bind its checksum."
      : group === "python" && !input
        ? "Select a single-file input dataset above."
        : video && !media
          ? "Choose the MP4 to calculate its checksum."
          : !worker
            ? "Select an enrolled worker."
            : !runtime
              ? "Ask the owner to prepare the image and share its exact version."
              : !main.trim()
                ? "Enter a main class."
                : (video || science) &&
                    fields[op].some((_, i) => !(i ? b : a).trim())
                  ? "Complete the operation settings."
                  : "";
  async function post(body: unknown, confirmation: string) {
    if (!window.confirm(confirmation)) return;
    setBusy(true);
    fail("");
    setNotice("");
    try {
      await request(endpoint, c.token, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(body),
      });
      setNotice("Saved. Refresh to check the latest decision.");
      c.refresh();
    } catch (e) {
      fail(message(e));
    } finally {
      setBusy(false);
    }
  }
  return (
    <div className="approvalReview stack">
      <div className="between wrap">
        <strong>Execution approval</strong>
        <button type="button" onClick={c.refresh}>
          Refresh approvals
        </button>
      </div>
      {active ? (
        <>
          <p>
            {active.status === "pending"
              ? "Waiting for " +
                active.worker +
                ". Open Runtimes → Check requests on that computer."
              : active.status === "configured"
                ? "Configured by the controller administrator. Start the matching local worker."
                : "Approved. The owner must select Start approved work in GRID Worker. Refresh before submission."}
          </p>
          <code>{active.digest}</code>
          <button
            type="button"
            disabled={busy}
            onClick={() =>
              post(
                { withdraw: active.id, digest: active.digest },
                "Withdraw this exact permission for future claims? Active tasks require separate cancellation. Configured grants will stay retired across restarts.",
              )
            }
          >
            {active.status === "pending"
              ? "Withdraw request"
              : "Revoke approval"}
          </button>
        </>
      ) : (
        <>
          {pin && (
            <>
              <small>{display(pin.kind)} · Approved image ID</small>
              <code>{pin.image_id}</code>
            </>
          )}
          <label>
            Target worker
            <select
              value={who}
              onChange={(e) => {
                setWho(e.target.value);
                setVer("");
              }}
            >
              <option value="">Choose an enrolled worker</option>
              {c.data?.workers.map((w) => (
                <option key={w.id} value={w.id}>
                  {w.id} · {w.health}
                </option>
              ))}
            </select>
          </label>
          {worker && (
            <small>
              {observed
                ? "Reported " + observed.status + " " + (observed.version || "")
                : "No fresh matching report. Check the image on the desktop."}{" "}
              {worker.memory_mib < ram
                ? "Last RAM offer is too low. Review limits before starting."
                : ""}
            </small>
          )}
          <label>
            Required runtime version
            <input
              value={runtime}
              onChange={(e) => setVer(e.target.value)}
              maxLength={64}
              placeholder="Exact version shown in GRID Worker"
            />
          </label>
          <div className="fields">
            <label>
              CPU share
              <select
                value={cpu}
                onChange={(e) => setCPU(Number(e.target.value))}
              >
                {[10, 50, 100].map((x) => (
                  <option key={x} value={x}>
                    {x}% of one CPU
                  </option>
                ))}
              </select>
            </label>
            <label>
              RAM limit
              <select
                value={ram}
                onChange={(e) => setRAM(Number(e.target.value))}
              >
                {[64, 128, 256, 512, 1024, 2048, 4096]
                  .filter(
                    (x) =>
                      x >=
                      (native || group === "python"
                        ? 64
                        : group === "java"
                          ? 256
                          : 512),
                  )
                  .map((x) => (
                    <option key={x} value={x}>
                      {x} MiB
                    </option>
                  ))}
              </select>
            </label>
          </div>
          {group === "java" && (
            <label>
              Requested main class
              <input
                value={main}
                onChange={(e) => setMain(e.target.value)}
                maxLength={160}
              />
            </label>
          )}
          {video && (
            <label>
              MP4 for checksum
              <input
                type="file"
                accept=".mp4"
                disabled={busy}
                onChange={async (e) => {
                  const f = e.target.files?.[0];
                  hash("");
                  if (!f) return;
                  setBusy(true);
                  fail("");
                  try {
                    if (f.size > 128 * 1048576)
                      throw Error("MP4 limit is 128 MiB.");
                    hash(
                      Array.from(
                        new Uint8Array(
                          await crypto.subtle.digest(
                            "SHA-256",
                            await f.arrayBuffer(),
                          ),
                        ),
                        (n) => n.toString(16).padStart(2, "0"),
                      ).join(""),
                    );
                  } catch (err) {
                    fail(message(err));
                  } finally {
                    setBusy(false);
                  }
                }}
              />
              <small>Upload this file after approval.</small>
              <code>{media}</code>
            </label>
          )}
          {(science || video) && (
            <>
              <label>
                Requested operation
                <select
                  value={op}
                  onChange={(e) => {
                    choose(e.target.value);
                    left("");
                    right("");
                  }}
                >
                  {(science
                    ? [
                        "multiply",
                        "statistics",
                        "solve",
                        "monte_carlo",
                        "integrate",
                        "optimize",
                      ]
                    : [
                        "convert",
                        "resize",
                        "compress",
                        "audio",
                        "frames",
                        "thumbnail",
                      ]
                  ).map((x) => (
                    <option key={x} value={x}>
                      {title(x)}
                    </option>
                  ))}
                </select>
              </label>
              {science && (
                <small>
                  Separate values with commas and matrix rows with line breaks.
                </small>
              )}
              {fields[op].map((label, i) => (
                <label key={label}>
                  {label}
                  <textarea
                    maxLength={4096}
                    value={i ? b : a}
                    onChange={(e) => (i ? right : left)(e.target.value)}
                  />
                </label>
              ))}
            </>
          )}
          <details>
            <summary>Exact configuration · 60 seconds per stage</summary>
            <pre>{JSON.stringify(config, null, 2)}</pre>
          </details>
          {issue && <small>{issue}</small>}
          <button
            type="button"
            className="primary"
            disabled={busy || !!issue}
            onClick={() =>
              post(
                { category: group, config },
                "Authorize this exact configuration on the controller and send it to " +
                  who +
                  " for independent owner consent? This authorizes transfer of the reviewed project to that worker.",
              )
            }
          >
            Request execution approval
          </button>
        </>
      )}
      {failure && <p role="alert">{failure}</p>}
      {notice && <small role="status">{notice}</small>}
      <details>
        <summary>Approval history · {rows.length}</summary>
        {!rows.length && <p>No recent requests.</p>}
        {rows.map((r) => (
          <div key={r.id}>
            <b>
              {r.worker} · {title(r.status)}
            </b>
            <small>
              {r.status !== "configured" && (
                <>
                  {r.status === "retired" ? "Retired " : "Requested "}
                  {new Date(r.requested).toLocaleString()}
                  {r.decided &&
                    " · Decision " + new Date(r.decided).toLocaleString()}
                  {r.revoked &&
                    r.status !== "retired" &&
                    " · Revoked " + new Date(r.revoked).toLocaleString()}
                </>
              )}
            </small>
            <code>{r.digest}</code>
            {!!r.config && (
              <pre>
                {JSON.stringify(
                  { manifest: r.manifest, configuration: r.config },
                  null,
                  2,
                )}
              </pre>
            )}
          </div>
        ))}
      </details>
    </div>
  );
}
