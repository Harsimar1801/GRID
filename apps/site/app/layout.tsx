import Link from "next/link";
import "@fontsource-variable/geist";
import "./style.css";
import { Header } from "./navigation";
import { meta, repo, version } from "./info";
export const metadata = {
  ...meta(),
  title: { default: meta().title, template: "%s | GRID" },
};
export default function Layout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body>
        <a className="skip" href="#main">
          Skip to content
        </a>
        <Header />
        <main id="main" tabIndex={-1}>
          {children}
        </main>
        <footer>
          <div className="wrap">
            <span>
              GRID <small>{version} Technical Preview</small>
            </span>
            <Link prefetch={false} href="/documentation/">
              Documentation
            </Link>
            <Link prefetch={false} href="/release-notes/">
              Release notes
            </Link>
            <Link prefetch={false} href="/security/">
              Security &amp; privacy
            </Link>
            <Link prefetch={false} href="/limitations/">
              Known limitations
            </Link>
            <a href={repo}>GitHub</a>
          </div>
        </footer>
      </body>
    </html>
  );
}
