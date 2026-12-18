"use client";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useRef, useState } from "react";
import { ArrowUpRight, Download, Github, Menu, X } from "lucide-react";
import { repo } from "./info";
const nav = [
  ["/", "Overview"],
  ["/architecture/", "Architecture"],
  ["/workloads/", "Workloads"],
  ["/documentation/", "Documentation"],
];
export function Header() {
  const path = usePathname();
  const [open, setOpen] = useState(false);
  const toggle = useRef<HTMLButtonElement>(null);
  return (
    <header
      onKeyDown={(e) => {
        if (e.key === "Escape" && open) {
          setOpen(false);
          toggle.current?.focus();
        }
      }}
    >
      <div className="wrap bar">
        <Link
          prefetch={false}
          onClick={() => setOpen(false)}
          href="/"
          className="brand"
          aria-label="GRID home"
        >
          <span aria-hidden="true" /> GRID
        </Link>
        <button
          ref={toggle}
          aria-label="Navigation menu"
          aria-controls="links"
          aria-expanded={open}
          className="menu"
          onClick={() => setOpen(!open)}
        >
          {open ? <X /> : <Menu />}
        </button>
        <nav id="links" aria-label="Main" className={open ? "open" : ""}>
          {nav.map(([url, label]) => (
            <Link
              prefetch={false}
              onClick={() => setOpen(false)}
              key={url}
              aria-current={path === url ? "page" : undefined}
              href={url}
            >
              {label}
            </Link>
          ))}
          <a className="hub" href={repo}>
            <Github size={17} />
            GitHub
            <ArrowUpRight size={14} />
          </a>
        </nav>
        <Link
          prefetch={false}
          onClick={() => setOpen(false)}
          className="btn small"
          href="/downloads/"
        >
          <Download size={16} />
          Downloads
        </Link>
      </div>
    </header>
  );
}
