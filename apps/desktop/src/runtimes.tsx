import { useState } from "react";
import { categories, gib, type Snapshot, type Settings } from "./model";

const kinds = [
  "python",
  "gcc",
  "clang",
  "java",
  "ffmpeg",
  "scientific",
  "cmake",
  "maven",
  "gradle",
  "go",
  "node",
];
type RuntimeAction =
  | "runtime-inbox"
  | "runtime-admit"
  | "runtime-approve"
  | "runtime-reject"
  | "runtime-revoke"
  | "start"
  | "runtime-status"
  | "runtime-prepare"
  | "runtime-clean";

export function Runtimes({
  snapshot,
  disabled,
  operate,
  save,
  revoke,
}: {
  snapshot: Snapshot;
  disabled: boolean;
  operate: (
    action: RuntimeAction,
    kind?: string,
    imageId?: string,
    category?: string,
  ) => void;
  save: (settings: Settings) => void;
  revoke: () => void;
}) {
  const [budget, setBudget] = useState(
    String(snapshot.settings.runtime_cache_mib),
  );
  const [cleanup, setCleanup] = useState(kinds[0]);
  const idle = !disabled && !snapshot.mode;
  const inventory = snapshot.inventory;
  return (
    <section className="activity runtime">
      <h1>Runtime capabilities</h1>
      <h2>Workload permissions</h2>
      <p>
        {snapshot.category
          ? categories[snapshot.category] + " allowed for this session."
          : "General-purpose workloads are disabled."}{" "}
        Stop the session before changing approvals. Use Revoke approval to block
        future assignments.
      </p>
      {snapshot.category && (
        <button disabled={disabled || snapshot.stopping} onClick={revoke}>
          {snapshot.inbox ? "Stop session" : "Revoke permission and stop"}
        </button>
      )}
      <div className="heading">
        <h2>Execution requests</h2>
        <button
          disabled={!idle || !snapshot.worker}
          onClick={() => operate("runtime-inbox")}
        >
          Check requests
        </button>
      </div>
      {!snapshot.worker ? (
        <p>Enroll in Connection to receive private requests.</p>
      ) : !snapshot.inbox ? (
        <p>
          Check requests to see controller-approved images and proposals for{" "}
          {snapshot.worker}. Participation stays off during review.
        </p>
      ) : !snapshot.inbox.requests.length ? (
        <p>No requests for this enrollment.</p>
      ) : null}
      {snapshot.download && (
        <label role="status">
          Project download · {snapshot.download.bytes.toLocaleString()} /{" "}
          {snapshot.download.total.toLocaleString()} bytes
          <progress
            value={snapshot.download.bytes}
            max={snapshot.download.total}
          />
        </label>
      )}
      {snapshot.inbox && snapshot.inbox.requests.length > 0 && (
        <h2>Requests and approval history</h2>
      )}
      {snapshot.inbox?.requests.map((r) => {
        const cfg = r.config;
        const pin = inventory?.profiles?.find(
          (p) =>
            p.image_id === cfg?.image_id &&
            p.kind ===
              (cfg.compiler ||
                cfg.profile ||
                (r.category === "video" ? "ffmpeg" : r.category)),
        );
        const version =
          cfg &&
          Object.entries(cfg).find(([key]) => key.endsWith("_version"))?.[1];
        const issue = !cfg
          ? ""
          : !pin
            ? "Image no longer approved. Ask the operator for a new request."
            : pin.status !== "ready"
              ? "Prepare " + pin.kind + " below, then check requests again."
              : pin.version !== version ||
                  pin.image_architecture !== snapshot.inbox?.arch
                ? "Runtime version or architecture differs. Ask for a compatible request."
                : Number(cfg.ram_mib) > snapshot.settings.ram
                  ? "Insufficient RAM. Review Contribution limits or ask for a smaller request."
                  : !snapshot.settings.image
                    ? "Prepare the base dataset image in setup."
                    : "";
        const confirm = (action: RuntimeAction, label: string) => {
          if (
            window.confirm(
              label +
                "\n" +
                categories[r.category] +
                " · " +
                r.worker +
                "\nApproval SHA-256\n" +
                r.digest,
            )
          )
            operate(
              action,
              r.id,
              r.digest,
              action === "start" ? r.category : "",
            );
        };
        return (
          <div className="review-card" key={r.id}>
            <strong>
              {categories[r.category]} · {r.status}
            </strong>
            <p>
              Requested {new Date(r.requested).toLocaleString()}
              {r.decided &&
                " · Decision " + new Date(r.decided).toLocaleString()}
              {r.revoked &&
                " · Revoked " + new Date(r.revoked).toLocaleString()}
            </p>
            <small>Approval SHA-256</small>
            <code>{r.digest}</code>
            {cfg && (
              <>
                <p>
                  {String(cfg.cpu_percent)}% of one CPU · {String(cfg.ram_mib)}{" "}
                  MiB · {pin?.kind} {String(version)} · Network and host access
                  disabled
                </p>
                {typeof cfg.package_sha256 === "string" && (
                  <>
                    <small>Package SHA-256</small>
                    <code>{cfg.package_sha256}</code>
                  </>
                )}
                <details>
                  <summary>Review manifest, inputs and limits</summary>
                  <pre>
                    {JSON.stringify(
                      { manifest: r.manifest, configuration: cfg },
                      null,
                      2,
                    )}
                  </pre>
                </details>
                <p>
                  {issue ||
                    "Compatible with this computer. Approval covers repeated matching tasks until revoked."}
                </p>
                <div className="actions">
                  {r.status === "pending" ? (
                    <>
                      <button
                        className="primary"
                        disabled={!idle || !!issue}
                        onClick={() =>
                          confirm(
                            "runtime-approve",
                            "Approve this exact invocation? Participation stays off.",
                          )
                        }
                      >
                        Approve request
                      </button>
                      <button
                        disabled={!idle}
                        onClick={() =>
                          confirm("runtime-reject", "Reject this request?")
                        }
                      >
                        Reject
                      </button>
                    </>
                  ) : (
                    <>
                      <button
                        className="primary"
                        disabled={!idle || !!issue}
                        onClick={() =>
                          confirm(
                            "start",
                            "Share resources for datasets and this invocation until stopped? GRID will verify the package and check any Python dependencies offline before starting.",
                          )
                        }
                      >
                        Start approved work
                      </button>
                      <button
                        disabled={!idle}
                        onClick={() =>
                          confirm(
                            "runtime-revoke",
                            "Revoke future assignments?",
                          )
                        }
                      >
                        Revoke approval
                      </button>
                    </>
                  )}
                </div>
              </>
            )}
          </div>
        );
      })}
      <h2>GPU participation</h2>
      <label className="check">
        <input type="checkbox" checked={false} disabled readOnly />
        Allow GPU workloads
      </label>
      <p>
        GRID currently runs CPU workloads. GPU devices are shown for inventory.
      </p>
      <p>
        {snapshot.gpus == null
          ? "GPU inventory unavailable."
          : snapshot.gpus.length
            ? snapshot.gpus
                .map((gpu) => gpu.model || gpu.vendor_id || "Unidentified GPU")
                .join(", ")
            : "No GPU devices reported."}
      </p>
      <h2>Runtime storage</h2>
      <p>Legacy local allowlist and workload files</p>
      <code>{snapshot.runtime_dir}</code>
      <form
        className="runtime-budget"
        onSubmit={(event) => {
          event.preventDefault();
          if (idle)
            save({ ...snapshot.settings, runtime_cache_mib: Number(budget) });
        }}
      >
        <label>
          Runtime cache limit (MiB)
          <input
            type="number"
            min={0}
            max={65536}
            required
            disabled={!idle}
            value={budget}
            onChange={(event) => setBudget(event.target.value)}
          />
        </label>
        <button disabled={!idle}>Save storage limit</button>
      </form>
      <div className="heading">
        <h2>Approved images</h2>
        <button
          disabled={!idle}
          onClick={() =>
            operate(snapshot.inbox ? "runtime-inbox" : "runtime-status")
          }
        >
          Refresh inventory
        </button>
      </div>
      {!!snapshot.mode && (
        <p role="status">
          {snapshot.mode.startsWith("runtime-") ? (
            <>
              <progress aria-label="Runtime operation" /> Checking the
              controller or local runtime cache…
            </>
          ) : (
            "Stop participation to inspect or change the runtime cache."
          )}
        </p>
      )}
      {!inventory ? (
        <p>Refresh inventory to read local preparation status.</p>
      ) : (
        <>
          <p>
            {gib(inventory.used_bytes)} / {gib(inventory.limit_bytes)} GiB
            accounted by GRID
          </p>
          {!inventory.profiles?.length && (
            <p>
              No images here. Check requests for the controller’s approved
              images.
            </p>
          )}
          {inventory.profiles?.map((profile) => (
            <div className="runtime-image" key={profile.kind}>
              <div>
                <strong>{profile.kind}</strong> {profile.version} ·{" "}
                {profile.status.replaceAll("_", " ")}
              </div>
              <code>{profile.image_id}</code>
              {profile.status === "missing_image" && (
                <p>
                  Ask your administrator to supply this exact Linux image in
                  Docker. GRID never pulls an unverified tag.
                </p>
              )}
              {profile.status === "docker_unavailable" && (
                <p>Start Docker and refresh.</p>
              )}
              {(profile.status === "over_budget" ||
                !snapshot.settings.runtime_cache_mib) && (
                <p>Set a sufficient runtime cache limit above.</p>
              )}
              {profile.status === "image_mismatch" && (
                <p>
                  Check the image ID and clean any obsolete GRID cache entry.
                </p>
              )}
              <button
                disabled={!idle || snapshot.settings.runtime_cache_mib === 0}
                onClick={() => {
                  if (
                    window.confirm(
                      "Prepare " +
                        profile.kind +
                        " using this reviewed local image?\n" +
                        profile.image_id,
                    )
                  )
                    operate(
                      snapshot.inbox ? "runtime-admit" : "runtime-prepare",
                      profile.kind,
                      profile.image_id,
                    );
                }}
              >
                Prepare {profile.kind}
              </button>
            </div>
          ))}
        </>
      )}
      <h2>Cleanup</h2>
      <p>
        Remove GRID’s local cache entry, including profiles retired from the
        allowlist.
      </p>
      <label>
        Runtime to clean
        <select
          value={cleanup}
          onChange={(event) => setCleanup(event.target.value)}
          disabled={!idle}
        >
          {kinds.map((kind) => (
            <option key={kind}>{kind}</option>
          ))}
        </select>
      </label>
      <button
        disabled={!idle}
        onClick={() => {
          if (
            window.confirm(
              "Remove the GRID runtime cache entry for " + cleanup + "?",
            )
          )
            operate("runtime-clean", cleanup);
        }}
      >
        Clean runtime
      </button>
    </section>
  );
}
