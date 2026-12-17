import { createHash } from "node:crypto";
import { lstatSync, readFileSync } from "node:fs";
import { join } from "node:path";
import assets from "../assets.json" with { type: "json" };

export function verifiedFiles(dir) {
  return Object.entries(assets).map(([name, expected]) => {
    if (!/^[\w.-]+\.(zip|exe|md|txt)$/.test(name))
      throw Error("Invalid asset name");
    const file = join(dir, name);
    const stat = lstatSync(file);
    if (!stat.isFile() || stat.size !== expected.bytes)
      throw Error("Unexpected file " + name);
    const bytes = readFileSync(file);
    if (createHash("sha256").update(bytes).digest("hex") !== expected.sha256)
      throw Error("SHA-256 mismatch for " + name);
    return [name, bytes];
  });
}
