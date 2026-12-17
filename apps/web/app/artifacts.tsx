import { useEffect, useRef, useState } from "react";
import { Download } from "lucide-react";
import { Cluster, bytes, time, request, useRead, message } from "./api";
import { Empty } from "./ui";

type Output = {
  id: string;
  name: string;
  kind: string;
  sha256: string;
  size_bytes: number;
};
type Manifest = {
  version: number;
  job_id: string;
  task_id: string;
  attempt_id: string;
  expires_at: string;
  artifacts: Output[];
};
const validName = /^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$/;
export function Artifacts({
  c,
  job,
  task,
}: {
  c: Cluster;
  job: string;
  task: string;
}) {
  const path = "/v1/jobs/" + job + "/tasks/" + task + "/artifacts";
  const { data, error, code } = useRead<Manifest>(
    path,
    c.token,
    c.manual,
    30000,
  );
  const [pending, set] = useState(""),
    [failure, warn] = useState("");
  const transfer = useRef<AbortController | null>(null);
  useEffect(() => () => transfer.current?.abort(), []);
  async function download(file: Output) {
    if (transfer.current) return;
    const stop = new AbortController();
    transfer.current = stop;
    set(file.id);
    warn("");
    try {
      if (
        !validName.test(file.id) ||
        !validName.test(file.name) ||
        !Number.isSafeInteger(file.size_bytes) ||
        file.size_bytes < 0 ||
        file.size_bytes > 64 * 1048576
      )
        throw new Error("Invalid artifact metadata.");
      const response = await request(path + "/" + file.id, c.token, {
        signal: AbortSignal.any([stop.signal, AbortSignal.timeout(180000)]),
      });
      if (
        response.headers.get("X-Checksum-SHA256") !== file.sha256 ||
        response.headers.get("Content-Length") !== String(file.size_bytes)
      )
        throw new Error("Artifact headers do not match this manifest.");
      const body = await response.arrayBuffer();
      const digest = Array.from(
        new Uint8Array(await crypto.subtle.digest("SHA-256", body)),
        (x) => x.toString(16).padStart(2, "0"),
      ).join("");
      if (body.byteLength !== file.size_bytes || file.sha256 !== digest)
        throw new Error("Artifact checksum mismatch. Download blocked.");
      if (stop.signal.aborted) return;
      const link = document.createElement("a");
      link.href = URL.createObjectURL(
        new Blob([body], { type: "application/octet-stream" }),
      );
      link.download = file.name;
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 30000);
    } catch (e) {
      if (!stop.signal.aborted) warn(message(e));
    } finally {
      stop.abort();
      transfer.current = null;
      set("");
    }
  }
  if (code === 404) return <Empty>No retained files for this task.</Empty>;
  if (error) return <Empty error>{error}</Empty>;
  if (!data) return <Empty loading>Reading artifact manifest…</Empty>;
  if (
    data.version !== 1 ||
    data.job_id !== job ||
    data.task_id !== task ||
    !Array.isArray(data.artifacts)
  )
    return <Empty error>Manifest does not match the selected task.</Empty>;
  if (!data.artifacts.length)
    return <Empty>No retained files for this task.</Empty>;
  return (
    <section aria-label="Artifact explorer">
      <div className="panelHead">
        <h2>Artifact explorer</h2>
        <small>Expires {time(data.expires_at)}</small>
      </div>
      <div className="scroll">
        <table>
          <thead>
            <tr>
              <th>Output</th>
              <th>Size</th>
              <th>SHA-256</th>
              <th>Download</th>
            </tr>
          </thead>
          <tbody>
            {data.artifacts.map((f) => (
              <tr key={f.id}>
                <td>
                  {f.name}
                  <small>{f.kind}</small>
                </td>
                <td>{bytes(f.size_bytes)}</td>
                <td className="digest">
                  <code>{f.sha256}</code>
                </td>
                <td>
                  <button
                    onClick={() => download(f)}
                    disabled={!!pending || !!c.error}
                    aria-label={"Download " + f.name}
                  >
                    <Download />
                    {pending === f.id ? "Verifying…" : "Download"}
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <footer>
        {failure && <div role="alert">{failure}</div>}Attempt{" "}
        <code>{data.attempt_id}</code> · Files are verified before saving.
      </footer>
    </section>
  );
}
