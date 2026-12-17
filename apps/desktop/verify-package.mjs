// Verify the payload of the actual NSIS bundle. No installer is executed.
import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = fileURLToPath(new URL("../../", import.meta.url));
const config = JSON.parse(readFileSync(join(root, "apps/desktop/tauri.conf.json")));
const installer = resolve(process.argv[2] ?? join(root, "apps/desktop/target/release/bundle/nsis",
  config.productName + "_" + config.version + "_x64-setup.exe"));
const scratch = mkdtempSync(join(tmpdir(), "grid-package-"));
const sha = file => createHash("sha256").update(readFileSync(file)).digest("hex");
const run = (exe, args) => execFileSync(exe, args, {cwd: root, stdio: "inherit", windowsHide: true});
try {
  const payload = join(scratch, "grid-worker.exe");
  const current = join(scratch, "reference.exe");
  run(process.env.SEVENZIP || "7z", ["e", installer, "grid-worker.exe", "-o"+scratch, "-aos"]);
  const runtime = join(scratch, "grid-lines");
  const ref = join(scratch, "reference-linux");
  run(process.env.SEVENZIP || "7z", ["e", installer, "grid-lines", "-o"+scratch, "-aos"]);
  execFileSync("go", ["build", "-trimpath", "-o", ref, "./cmd/grid-lines"], {
    cwd: root, env: {...process.env, CGO_ENABLED:"0", GOOS:"linux", GOARCH:"amd64"},
  });
  if (sha(runtime) !== sha(ref)) throw Error("Unexpected dataset runtime");
  run(process.env.GOVULNCHECK || "govulncheck", ["-mode", "binary", runtime]);
  run("go", ["build", "-trimpath", "-ldflags", "-X=grid.local/grid/internal/sandbox.datasetHash="+sha(runtime), "-o", current, "./cmd/worker"]);
  if (sha(payload) !== sha(current)) throw Error("Stale or unexpected worker in installer");
  run("go", ["version", "-m", payload]);
  run(process.env.GOVULNCHECK || "govulncheck", ["-mode", "binary", payload]);
  console.log("Verified SHA-256", { installer: sha(installer), worker: sha(payload) });
} finally {
  rmSync(scratch, {recursive: true, force: true});
}
