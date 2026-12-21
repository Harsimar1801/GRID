"use client";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useRef, useState } from "react";
import { ArrowUpRight, ChevronDown, Menu, X } from "lucide-react";
import { repo } from "./info";

const product = [
  ["/#how-it-works", "How GRID works"],
  ["/workloads/", "Supported workloads"],
  ["/getting-started/", "Getting started"],
  ["/release-notes/", "Release notes"],
];

export function Header() {
  const path = usePathname();
  const [open, setOpen] = useState(false);
  const [expanded, setExpanded] = useState(false);
  const toggle = useRef<HTMLButtonElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  function close() {
    setOpen(false);
    setExpanded(false);
  }
  return (
    <header
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget)) close();
      }}
      onKeyDown={(e) => {
        if (e.key !== "Escape") return;
        if (expanded) {
          setExpanded(false);
          trigger.current?.focus();
        } else if (open) {
          close();
          toggle.current?.focus();
        }
      }}
    >
      <div className="wrap bar">
        <Link
          prefetch={false}
          onClick={close}
          href="/"
          className="brand"
          aria-label="GRID home"
        >
          <svg
            width="33"
            height="33"
            viewBox="0 0 36 36"
            fill="currentColor"
            aria-hidden="true"
          >
            <path d="M18 1 35 10 18 19 1 10ZM1 18l6-3 11 6 11-6 6 3-17 9ZM1 26l6-3 11 6 11-6 6 3-17 9Z" />
          </svg>
          GRID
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
          <div
            className="product"
            onBlur={(e) => {
              if (!e.currentTarget.contains(e.relatedTarget))
                setExpanded(false);
            }}
          >
            <button
              ref={trigger}
              aria-controls="products"
              aria-expanded={expanded}
              onClick={() => setExpanded(!expanded)}
            >
              Product <ChevronDown size={15} />
            </button>
            <div id="products" hidden={!expanded}>
              {product.map(([url, label]) => (
                <Link key={url} prefetch={false} onClick={close} href={url}>
                  {label}
                </Link>
              ))}
            </div>
          </div>
          {["Architecture", "Documentation"].map((label) => {
            const url = "/" + label.toLowerCase() + "/";
            return (
              <Link
                key={url}
                prefetch={false}
                onClick={close}
                aria-current={path === url ? "page" : undefined}
                href={url}
              >
                {label}
              </Link>
            );
          })}
          <a className="hub" href={repo}>
            GitHub <ArrowUpRight size={16} />
          </a>
        </nav>
        <Link
          prefetch={false}
          onClick={close}
          className="btn small"
          href="/downloads/"
        >
          Download
        </Link>
      </div>
    </header>
  );
}
