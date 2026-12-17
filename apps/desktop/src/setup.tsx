import { useState } from "react";
import { Cpu, ShieldCheck, Plug } from "lucide-react";
import { gib, type Snapshot, type Settings } from "./model";

type Props = {
  s: Snapshot;
  disabled: boolean;
  act: (
    action: string,
    settings?: Settings,
    options?: Record<string, string | boolean>,
  ) => Promise<void>;
  close: () => void;
  limits: () => void;
};
const engines: Record<string, string> = {
  ready: "Linux engine ready",
  missing: "Docker CLI missing. Install Docker Desktop and reopen GRID.",
  stopped: "Start Docker Desktop and wait for the engine.",
  incompatible: "Switch Docker to Linux containers on an x64 PC.",
  unavailable: "Check access to your temporary folder.",
};
export function Setup({ s, disabled, act, close, limits }: Props) {
  const [step, go] = useState(0);
  const [address, setAddress] = useState(s.settings.address);
  const [code, setCode] = useState("");
  const checks = s.setup || {};
  const result = checks.result;
  const run = (name: string) => void act("setup-" + name);
  const ready = checks.docker === "ready";
  const locked = disabled || !!s.mode;
  const settings = { ...s.settings, address: address.trim() };
  const title = [
    "Check this computer",
    "Prepare the dataset runtime",
    "Pair with your cluster",
    "Review your contribution",
  ][step];
  return (
    <form className="wizard" onSubmit={(e) => e.preventDefault()}>
      <div className="heading">
        <small>GRID Worker setup · Step {step + 1} of 4</small>
        <button type="button" disabled={locked} onClick={close}>
          Close setup
        </button>
      </div>
      <progress aria-label="Setup progress" max={4} value={step + 1} />
      <h1>{title}</h1>
      <fieldset disabled={locked}>
        {step === 0 && (
          <>
            <h3>
              <Cpu /> {s.hardware.model || "This computer"}
            </h3>
            <p>
              {s.hardware.cores} logical processors ·{" "}
              {s.hardware.total
                ? gib(s.hardware.total) + " GiB RAM"
                : "RAM unavailable"}{" "}
              · CPU workloads only
            </p>
            <p>
              Check Docker, Windows Subsystem for Linux (WSL) and local
              hardware. Nothing is shared or installed.
            </p>
            <button className="primary" onClick={() => run("check")}>
              {checks.docker ? "Check again" : "Check prerequisites"}
            </button>
            {checks.docker && (
              <>
                <h2>Docker Desktop</h2>
                <p>{engines[checks.docker]}</p>
                <p>
                  WSL status {checks.wsl ? "available" : "unconfirmed"}. Docker
                  can also use Hyper-V.
                </p>
                {s.gpus?.map((gpu, i) => (
                  <p key={i}>{gpu.model || "GPU detected"}</p>
                ))}
                {!ready && (
                  <>
                    <p>
                      For the WSL backend, enable virtualization, install WSL
                      from Microsoft Store and restart if prompted. Download
                      Docker Desktop for Windows x64 from Docker, review its
                      terms, approve installation and start it. Reopen GRID
                      after installation.
                    </p>
                    <div className="actions">
                      <button onClick={() => run("wsl")}>
                        Open WSL in Microsoft Store
                      </button>
                      <button onClick={() => run("docker")}>
                        Open Docker installation guide
                      </button>
                    </div>
                  </>
                )}
                {checks.login != null && (
                  <label className="check">
                    <input
                      type="checkbox"
                      checked={checks.login}
                      onChange={(e) =>
                        run(e.target.checked ? "login" : "unlogin")
                      }
                    />{" "}
                    Open GRID when I sign in to Windows (participation stays
                    off)
                  </label>
                )}
              </>
            )}
          </>
        )}
        {step === 1 && (
          <>
            <h3>
              <ShieldCheck /> GRID dataset processor · Linux x64
            </h3>
            <p>
              Prepare the included processor in local Docker without downloading
              an image. This uses disk space. Your computer stays disconnected.
            </p>
            {s.settings.image && (
              <>
                <p>Configured image</p>
                <code>{s.settings.image}</code>
              </>
            )}
            <button
              className="primary"
              onClick={() => {
                if (
                  !s.settings.image ||
                  window.confirm(
                    "Replace your saved image pin with the bundled runtime?",
                  )
                )
                  run("prepare");
              }}
            >
              Prepare bundled runtime
            </button>
          </>
        )}
        {step === 2 && (
          <>
            {s.worker ? (
              <p className="verified">
                <ShieldCheck />
                Enrolled as {s.worker} on {s.settings.address}
              </p>
            ) : (
              <>
                <p>
                  Ask your administrator for a private five-minute invitation.
                  Check that the address matches before entering the code.
                </p>
                <button onClick={() => run("discover")}>
                  <Plug />
                  Find controller on Wi-Fi or Ethernet
                </button>
                {result?.includes(":") && (
                  <button onClick={() => setAddress(result)}>
                    Use {result}
                  </button>
                )}
              </>
            )}
            <button onClick={() => run("tailnet")}>Check Tailscale</button>
            {checks.tailnet && (
              <p role="status">
                Your Tailscale IPv4 is <code>{checks.tailnet}</code>.
              </p>
            )}
            <p>
              For Tailscale, sign in separately and have the administrator
              authorize this device. Share your Tailscale IPv4 with the operator
              privately and enter the controller&apos;s overlay IPv4 and port.
            </p>
            <label>
              Private controller address
              <input
                spellCheck={false}
                disabled={!!s.worker}
                value={address}
                maxLength={24}
                onChange={(e) => setAddress(e.target.value)}
              />
            </label>
            <button onClick={() => void act("setup-test", settings)}>
              Test connection
            </button>
            {result && !result.includes(":") && <p role="status">{result}</p>}
            {!s.worker &&
              (s.has_bundle ? (
                <>
                  <p>
                    Certificate bundle present. Retry registration without
                    another code.
                  </p>
                  <button onClick={() => void act("enroll", settings)}>
                    Retry enrollment
                  </button>
                </>
              ) : (
                <>
                  <label>
                    Invitation code
                    <input
                      type="password"
                      autoComplete="off"
                      spellCheck={false}
                      maxLength={26}
                      value={code}
                      onChange={(e) => setCode(e.target.value.trim())}
                    />
                  </label>
                  <p>
                    Pairing installs a private worker certificate and registers
                    this device. It does not accept work.
                  </p>
                  <button
                    className="primary"
                    disabled={code.length !== 26}
                    onClick={() => {
                      setCode("");
                      void act("setup-pair", settings, { code });
                    }}
                  >
                    Pair and enroll
                  </button>
                </>
              ))}
          </>
        )}
        {step === 3 && (
          <>
            <p>
              {s.worker} · {s.settings.address}
            </p>
            <p>
              {s.settings.cpu} CPU slots · {s.settings.ram} MiB RAM ·{" "}
              {s.settings.tasks} concurrent task limit
            </p>
            <p>
              GRID runs one task on one CPU. Docker uses additional memory. GPU
              computation is disabled. Choose Contribution to edit limits or
              share GPU inventory.
            </p>
            <p>
              Finish with sharing off. Select Allow datasets &amp; start on
              Overview when you are ready. Stop at any time from Overview or the
              tray.
            </p>
            <button onClick={limits}>Edit limits</button>
          </>
        )}
        <div className="actions">
          {step > 0 && (
            <button
              onClick={() => {
                setCode("");
                go(step - 1);
              }}
            >
              Back
            </button>
          )}
          <button
            className={step === 3 ? "primary" : ""}
            disabled={
              step === 0
                ? !ready
                : step === 1
                  ? !s.settings.image
                  : step === 2
                    ? !s.worker
                    : false
            }
            onClick={() => (step === 3 ? close() : go(step + 1))}
          >
            {step === 3 ? "Finish with sharing off" : "Continue"}
          </button>
        </div>
      </fieldset>
      {s.mode && <p role="status">Working… Participation is off.</p>}
    </form>
  );
}
