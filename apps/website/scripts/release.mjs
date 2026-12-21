import { createHash } from "node:crypto";
import { lstatSync, readFileSync } from "node:fs";
import { join } from "node:path";
import assets from "../assets.json" with { type: "json" };
import release from "../release.json" with { type: "json" };

export async function verifyGitHubRelease(fetchRelease = fetch) {
  const { repository, tag } = release;
  const response = await fetchRelease(
    `https://api.github.com/repos/${repository}/releases/tags/${tag}`,
    { signal: AbortSignal.timeout(15_000) },
  );
  if (!response.ok)
    throw Error(`GitHub release ${tag} returned HTTP ${response.status}`);
  const published = await response.json();
  if (
    published.draft !== false ||
    published.tag_name !== tag ||
    published.prerelease !== true ||
    !Array.isArray(published.assets) ||
    published.assets.length !== Object.keys(assets).length
  )
    throw Error("Expected a published GitHub release for " + tag);
  const prefix = `https://github.com/${repository}/releases/download/${tag}/`;
  for (const [name, expected] of Object.entries(assets)) {
    const asset = published.assets.find((entry) => entry.name === name);
    if (
      asset?.state !== "uploaded" ||
      asset.browser_download_url !== prefix + name ||
      asset.size !== expected.bytes ||
      asset.digest !== "sha256:" + expected.sha256
    )
      throw Error(
        "Published asset does not match the reviewed release: " + name,
      );
  }
}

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
