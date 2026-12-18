import { origin, sections } from "./info";
export const dynamic = "force-static";
export default function sitemap() {
  return origin
    ? ["/", ...sections.map((s) => "/" + s + "/")].map((path) => ({
        url: new URL(path, origin).href,
      }))
    : [];
}
