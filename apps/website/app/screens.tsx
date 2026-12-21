"use client";
import Image from "next/image";
import { useState } from "react";
import { Maximize2 } from "lucide-react";

const views = [
  [
    "Workload Studio",
    "/studio.webp",
    "A scientific matrix multiplication with the approved CPU, memory and time limits.",
  ],
  [
    "Benchmarks",
    "/benchmarks.webp",
    "A local line-count run with one worker. A distributed comparison is still unavailable.",
  ],
];
export function Screens() {
  const [view, select] = useState(0);
  const [name, file, caption] = views[view];
  return (
    <figure className="screens">
      <div className="switch" role="group" aria-label="Dashboard screenshots">
        {views.map(([label], index) => (
          <button
            key={label}
            aria-pressed={index === view}
            onClick={() => select(index)}
          >
            {label}
          </button>
        ))}
      </div>
      <a
        className="capture"
        href={file}
        target="_blank"
        rel="noopener"
        aria-label={"Open full-size " + name + " screenshot in a new tab"}
      >
        <Image
          unoptimized
          src={file}
          alt={name + " in the GRID console. " + caption}
          width={1440}
          height={900}
        />
      </a>
      <figcaption aria-live="polite">
        {caption}{" "}
        <a href={file} target="_blank" rel="noopener">
          Full size <Maximize2 size={14} />
        </a>
      </figcaption>
    </figure>
  );
}
