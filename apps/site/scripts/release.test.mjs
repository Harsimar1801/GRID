import test from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { verifiedFiles } from "./release.mjs";
import assets from "../assets.json" with { type: "json" };

test("missing and substituted release files fail closed", () => {
  const dir = mkdtempSync(join(tmpdir(), "site-check-"));
  try {
    assert.throws(() => verifiedFiles(dir), /ENOENT/);
    const [name, info] = Object.entries(assets)[0];
    writeFileSync(join(dir, name), Buffer.alloc(info.bytes));
    assert.throws(() => verifiedFiles(dir), /SHA-256 mismatch/);
  } finally {
    rmSync(dir, { recursive: true });
  }
});
