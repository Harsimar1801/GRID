import { mkdirSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { createRequire } from "node:module";
import { execFileSync } from "node:child_process";
import { verifiedFiles, verifyGitHubRelease } from "./release.mjs";
import release from "../release.json" with { type: "json" };

const dir =
  "../../dist/windows/technical-preview/" +
  release.tag.slice(1) +
  "/github/assets";
const mode =
  process.env.GRID_SITE_DOWNLOADS || (process.env.VERCEL === "1" ? "github" : "pending");
if (mode === "local" && process.env.VERCEL)
  throw Error("Local release files cannot be exported on Vercel");
if (!["local", "pending", "github"].includes(mode))
  throw Error("Unknown download mode");
const files = mode === "local" ? verifiedFiles(dir) : [];
if (mode === "github") await verifyGitHubRelease();
console.log("GRID static site download mode", mode);
execFileSync(
  process.execPath,
  [createRequire(import.meta.url).resolve("next/dist/bin/next"), "build"],
  {
    stdio: "inherit",
    env: {
      ...process.env,
      GRID_SITE_SOURCE: mode,
      NEXT_TELEMETRY_DISABLED: "1",
    },
  },
);
if (files.length) {
  mkdirSync("out/files", { recursive: true });
  for (const [name, data] of files)
    writeFileSync(join("out/files", name), data, { flag: "wx" });
  verifiedFiles("out/files");
}
