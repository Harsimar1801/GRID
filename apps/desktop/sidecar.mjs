import { execFileSync } from "node:child_process";
import { mkdirSync } from "node:fs";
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
execFileSync("go", ["build", "-trimpath", "-o", path, "../../cmd/worker"], {
  stdio: "inherit",
});
