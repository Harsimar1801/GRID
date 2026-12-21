import assets from "../assets.json";
import release from "../release.json";
export const pages = {
  downloads: [
    "Downloads",
    "Choose the Windows x64 controller or worker installer. Check file hashes, system requirements and setup instructions.",
  ],
  "getting-started": [
    "Getting started",
    "Install both apps on one Windows PC and filter a small CSV file. Add trusted workers when you’re ready.",
  ],
  architecture: [
    "Architecture",
    "Follow a dataset or an approved task graph through the queue, isolated execution and result verification.",
  ],
  workloads: [
    "Supported workloads",
    "Start with built-in dataset operations or review the requirements for an experimental runtime.",
  ],
  documentation: [
    "Documentation",
    "Find setup instructions, workload examples and guidance for operating a private cluster.",
  ],
  "release-notes": [
    "Release notes",
    "Changes and local verification results for the GRID v0.3.0 Technical Preview.",
  ],
  security: [
    "Security and privacy",
    "Understand worker consent, credentials, network access and the data your cluster retains.",
  ],
  limitations: [
    "Known limitations",
    "Review the preview’s testing boundaries and deployment constraints before you start.",
  ],
} as const;
export type Section = keyof typeof pages;
export const sections = Object.keys(pages) as Section[];
export const repo = "https://github.com/" + release.repository;
export const version = release.tag;
export const previousRelease = repo + "/releases/tag/" + release.previousTag;
export const tag = repo + "/releases/tag/" + version;
export const mode = process.env.GRID_SITE_SOURCE || "pending";
export const source =
  mode === "local"
    ? "/files/"
    : mode === "github"
      ? repo + "/releases/download/" + version + "/"
      : null;
export function asset(key: string) {
  const found = Object.entries(assets).find(([n]) => n.includes(key));
  if (!found) throw Error("Unknown release asset " + key);
  const [name, meta] = found;
  return { name, ...meta, href: source ? source + name : null };
}
export const origin = process.env.GRID_SITE_URL;
export function meta(slug?: Section) {
  const [title, description] = slug
    ? pages[slug]
    : [
        "GRID — Distributed computing on your own PCs",
        "Pool CPU resources on a private network. Install GRID for Windows, connect consenting workers and run datasets and approved distributed task graphs.",
      ];
  const url = origin
    ? new URL(slug ? "/" + slug + "/" : "/", origin).href
    : undefined;
  return {
    title,
    description,
    alternates: url ? { canonical: url } : undefined,
    openGraph: { title, description, url, siteName: "GRID", type: "website" },
    twitter: { card: "summary", title, description },
  };
}
