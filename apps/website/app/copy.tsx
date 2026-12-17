"use client";
import { Check, Copy } from "lucide-react";
import { useState } from "react";

export function Checksum({ hash, label }: { hash: string; label: string }) {
  const [message, setMessage] = useState("");
  return (
    <div className="checksum">
      <button
        onClick={async () => {
          try {
            await navigator.clipboard.writeText(hash);
            setMessage("Copied");
          } catch {
            setMessage("Select the hash to copy manually");
          }
        }}
        aria-label={"Copy " + label + " SHA-256"}
      >
        {message === "Copied" ? <Check size={15} /> : <Copy size={15} />}{" "}
        SHA-256
      </button>
      <span role="status">{message}</span>
      <code>{hash}</code>
    </div>
  );
}
