import { createServer } from "node:http";
import { readFile } from "node:fs/promises";
import { resolve, sep, extname } from "node:path";
import config from "../vercel.json" with { type: "json" };

const root = resolve("out");
const port = Number(process.env.GRID_SITE_PREVIEW_PORT ?? 3100);
const responseHeaders = Object.fromEntries(
  config.headers
    .find(({ source }) => source === "/(.*)")
    .headers.map(({ key, value }) => [key, value]),
);
const types = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css",
  ".js": "text/javascript",
  ".txt": "text/plain",
  ".woff2": "font/woff2",
  ".svg": "image/svg+xml",
  ".webp": "image/webp",
  ".xml": "application/xml",
  ".zip": "application/zip",
};
createServer(async (req, res) => {
  try {
    const path = decodeURIComponent(
      new URL(req.url, "http://localhost").pathname,
    );
    const file = resolve(
      root,
      "." + path + (path.endsWith("/") ? "index.html" : ""),
    );
    if (!file.startsWith(root + sep)) throw Error();
    const body = await readFile(file);
    res.writeHead(200, {
      ...responseHeaders,
      "Content-Type": types[extname(file)] || "application/octet-stream",
    });
    res.end(body);
  } catch {
    res.writeHead(404, responseHeaders);
    res.end("Not found");
  }
}).listen(port, "127.0.0.1", () => console.log(`http://127.0.0.1:${port}/`));
