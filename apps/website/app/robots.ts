import { origin } from "./info";
export const dynamic = "force-static";
export default function robots() {
  return {
    rules: { userAgent: "*", ...(origin ? { allow: "/" } : { disallow: "/" }) },
    sitemap: origin ? new URL("/sitemap.xml", origin).href : undefined,
  };
}
