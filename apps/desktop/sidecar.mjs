import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdirSync, readFileSync } from "node:fs";
const host = execFileSync("rustc", ["-vV"], { encoding: "utf8" }).match(
  /^host: (\S+)/m,
)[1];
if (
  process.env.TAURI_ENV_TARGET_TRIPLE &&
  process.env.TAURI_ENV_TARGET_TRIPLE !== host
)
  throw Error("Build the worker on its target host.");
mkdirSync("binaries", { recursive: true });
const path =
  "binaries/grid-worker-" + host + (process.platform === "win32" ? ".exe" : "");
const runtime = "binaries/grid-lines";
execFileSync("go", ["build", "-trimpath", "-o", runtime, "../../cmd/grid-lines"], {
  env: { ...process.env, GOOS: "linux", GOARCH: "amd64", CGO_ENABLED: "0" },
  stdio: "inherit",
});
const hash = createHash("sha256").update(readFileSync(runtime)).digest("hex");
execFileSync("go", ["build", "-trimpath", "-ldflags", "-X=grid.local/grid/internal/sandbox.datasetHash="+hash, "-o", path, "../../cmd/worker"], {
  stdio: "inherit",
});
