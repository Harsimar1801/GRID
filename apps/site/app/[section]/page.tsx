import Link from "next/link";
import { notFound } from "next/navigation";
import { meta, pages, sections, type Section } from "../info";
import { Downloads } from "../downloads";
import {
  Architecture,
  Documentation,
  GettingStarted,
  Limitations,
  Release,
  Security,
  Workloads,
} from "../guides";
import "./pages.css";

type Props = { params: Promise<{ section: string }> };
const articles = {
  downloads: Downloads,
  architecture: Architecture,
  documentation: Documentation,
  workloads: Workloads,
  security: Security,
  limitations: Limitations,
  "getting-started": GettingStarted,
  "release-notes": Release,
};
export const dynamicParams = false;
export function generateStaticParams() {
  return sections.map((section) => ({ section }));
}
async function current({ params }: Props) {
  const { section } = await params;
  const slug = section as Section;
  if (!sections.includes(slug)) notFound();
  return slug;
}
export async function generateMetadata(props: Props) {
  return meta(await current(props));
}
export default async function Page(props: Props) {
  const slug = await current(props);
  const Content = articles[slug];
  const [title, description] = pages[slug];
  return (
    <div className={"wrap inner " + (slug === "downloads" ? "wide" : "")}>
      {slug !== "downloads" && (
        <aside>
          <nav aria-label="Guide pages">
            {sections.map((key) => (
              <Link
                prefetch={false}
                key={key}
                href={"/" + key + "/"}
                aria-current={slug === key ? "page" : undefined}
              >
                {pages[key][0]}
              </Link>
            ))}
          </nav>
        </aside>
      )}
      <article>
        <h1>{title}</h1>
        <p className="lead">{description}</p>
        <Content />
      </article>
    </div>
  );
}
