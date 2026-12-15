import { useEffect, useRef, type ReactNode } from "react";
import {
  Cable,
  CloudOff,
  LoaderCircle,
  X,
  Inbox,
  ArrowUpRight,
} from "lucide-react";
import { Cluster, title } from "./api";
export const id = (s: string) => s.slice(0, 8);
export function Badge({ state }: { state: string }) {
  const value = state.toLowerCase();
  return (
    <span className={"badge " + value.replaceAll(" ", "-")}>
      <i />
      {title(state)}
    </span>
  );
}
export function Empty({
  children,
  loading,
  error,
  action,
}: {
  children: ReactNode;
  loading?: boolean;
  error?: boolean;
  action?: ReactNode;
}) {
  const Icon = loading ? LoaderCircle : error ? CloudOff : Inbox;
  return (
    <div className="empty" role={error ? "alert" : "status"}>
      <Icon className={loading ? "spin" : ""} size={24} />
      <div>{children}</div>
      {action}
    </div>
  );
}
export function Access({ c }: { c: Cluster }) {
  if (c.token && !c.error) return <Empty loading>Loading cluster data…</Empty>;
  return (
    <Empty
      error={!!c.error}
      action={
        <button onClick={c.connect}>
          <Cable />
          Connect controller
        </button>
      }
    >
      {c.error || "Connect with your operator token to see live cluster data."}
    </Empty>
  );
}
export function Modal({
  name,
  close,
  children,
}: {
  name: string;
  close: () => void;
  children: ReactNode;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  useEffect(() => {
    const d = ref.current!;
    d.showModal();
    return () => d.close();
  }, []);
  return (
    <dialog
      aria-label={name}
      ref={ref}
      onCancel={close}
      onClick={(e) => {
        if (e.target === ref.current) close();
      }}
    >
      <div className="dialogBody">
        <div className="between">
          <h2>{name}</h2>
          <button className="icon ghost" aria-label="Close" onClick={close}>
            <X />
          </button>
        </div>
        {children}
      </div>
    </dialog>
  );
}
export function Meter({ value }: { value?: number | null }) {
  return (
    <span className="meter">
      <span style={{ width: Math.min(100, Math.max(0, value ?? 0)) + "%" }} />
    </span>
  );
}
export function JobLink({ job }: { job: string }) {
  return (
    <a className="inline" href={"#workloads/" + job}>
      <code>{id(job)}</code>
      <ArrowUpRight />
    </a>
  );
}
export function KeyValue({ items }: { items: [string, ReactNode][] }) {
  return (
    <dl>
      {items.map(([label, val]) => (
        <div key={label}>
          <dt>{label}</dt>
          <dd>{val ?? "—"}</dd>
        </div>
      ))}
    </dl>
  );
}
