import test from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { verifiedFiles, verifyGitHubRelease } from "./release.mjs";
import assets from "../assets.json" with { type: "json" };
import release from "../release.json" with { type: "json" };

test("GitHub mode requires the published assets and reviewed digests", async () => {
  const prefix = `https://github.com/${release.repository}/releases/download/${release.tag}/`;
  const published = {
    draft: false,
    prerelease: true,
    tag_name: release.tag,
    assets: Object.entries(assets).map(([name, asset]) => ({
      name,
      state: "uploaded",
      browser_download_url: prefix + name,
      size: asset.bytes,
      digest: "sha256:" + asset.sha256,
    })),
  };
  await verifyGitHubRelease(async () => Response.json(published));
  published.draft = true;
  await assert.rejects(
    verifyGitHubRelease(async () => Response.json(published)),
    /Expected a published GitHub release/,
  );
  published.draft = false;
  published.assets.push({ ...published.assets[0] });
  await assert.rejects(
    verifyGitHubRelease(async () => Response.json(published)),
    /Expected a published GitHub release/,
  );
  published.assets.pop();
  published.assets[0].browser_download_url =
    "https://example.com/unreviewed.exe";
  await assert.rejects(
    verifyGitHubRelease(async () => Response.json(published)),
    /does not match/,
  );
  await assert.rejects(
    verifyGitHubRelease(async () => new Response(null, { status: 404 })),
    /HTTP 404/,
  );
});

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
