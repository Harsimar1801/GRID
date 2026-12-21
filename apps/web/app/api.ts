import { useState, useEffect, useCallback, useRef } from "react";

export type Job = {
  id: string;
  state: string;
  kind?: string;
  name?: string;
  created_at?: string;
  updated_at?: string;
  priority?: number;
  completed: number;
  partitions: number;
  lines?: number;
  min_cpu: number;
  min_ram_mib: number;
  batch_checkpoints: boolean;
};
export type Hardware = {
  cpu_model?: string;
  cpu_architecture: string;
  operating_system: string;
  logical_cores?: number;
  physical_cores?: number;
  ram_total_bytes?: string;
  ram_available_bytes?: string;
  storage_available_bytes?: string;
  cpu_utilization_percent?: number;
  battery_percent?: number;
  charging?: boolean;
  power_participation?: string;
  sha256_v1_bytes_per_second?: string;
  gpus?: { devices?: { model?: string; vendor_id?: string }[] };
  limits: { cpu_slots: number; memory_mib: number; concurrent_tasks: number };
};
export type Worker = {
  id: string;
  health: string;
  health_reason: string;
  cpu_slots: number;
  memory_mib: number;
  hardware_profile?: Hardware;
  registered_at: string;
  heartbeat_at?: string;
  telemetry_received_at?: string;
  draining: boolean;
  overloaded: boolean;
  task_id?: string;
  attempts?: number;
  task_state?: string;
  job_id?: string;
  dataset_execution: boolean;
  predefined_operations: boolean;
  checkpoint_version: number;
  history?: { observed_at: string; event: string }[];
};
export type Move = {
  id: number;
  source: string;
  worker_id: string;
  job_id: string;
  task_id: string;
  observed_at: string;
};
export type Snapshot = {
  id: string;
  at: string;
  jobs: Job[];
  workers: Worker[];
  queue: Record<string, number>;
  throughput: number;
  moves: Move[];
};
export type ETA = {
  observed_at: string;
  confidence: string;
  remaining_seconds: number | null;
  lower_seconds: number | null;
  upper_seconds: number | null;
  reason: string;
  eligible_slots: number;
  checkpoint_bytes: number;
};
export type Task = {
  id: string;
  video_percent?: number;
  state: string;
  attempts: number;
  worker_id?: string;
  expires_at?: string;
};
export type Entry = {
  worker_id: string;
  task_id: string;
  ordinal: number;
  event: string;
  observed_at: string;
  reason?: string;
  records?: number;
  batches?: number;
};
export type Attempt = {
  worker_id: string;
  task_id: string;
  ordinal: number;
  leased_at: string;
  started_at?: string;
  ended_at?: string;
  outcome?: string;
  failure_class?: string;
  restored_batches: number;
};
export type Activity = {
  attempts: Attempt[];
  checkpoints: Entry[];
  recovery: Entry[];
};
export type Decision = {
  job_id: string;
  task_id: string;
  ordinal: number;
  leased_at: string;
  decision: {
    worker: string;
    strategy: string;
    eligible: number;
    scored?: number;
    score: number;
    fairness_override: boolean;
    features: number[];
    transfer_seconds: number;
    compute_seconds: number;
    task_seconds: number;
    runtime?: {
      profile: string;
      version: string;
      architecture: string;
      image_cached: boolean;
      cached_project_bytes: number;
      prepared_dependencies: number;
      build_cached: boolean;
      preparation_seconds: number;
      artifact_seconds: number;
      estimate_source: string;
      history_samples: number;
      reason: string;
      excluded?: Record<string, number>;
      required_storage_bytes: number;
      available_storage_bytes: number;
    };
    available_cpu: number;
    available_ram_mib: number;
    balance?: { action: string; from?: string };
  };
};
export type Run = {
  id: string;
  updated_at: string;
  name?: string;
  kind: string;
  signature: string;
  workers: number;
  peak_workers: number | null;
  retries: number;
  partitions: number;
  bytes: number;
  seconds: number;
  recovery: number | null;
  eta_error: number | null;
};
export type Dataset = {
  id: string;
  name: string;
  format: string;
  size_bytes: number;
};
export const base = "http://127.0.0.1:55052";
export const format = (x: number, digits = 1) =>
  x.toLocaleString("en-US", { maximumFractionDigits: digits });
export function bytes(x?: number | string) {
  if (x == null || !Number.isFinite(Number(x))) return "—";
  const i = Math.min(
    4,
    Math.floor(Math.log(Math.max(1, Number(x))) / Math.log(1024)),
  );
  return (
    format(Number(x) / 1024 ** i, 2) +
    " " +
    ["B", "KiB", "MiB", "GiB", "TiB"][i]
  );
}
export function duration(s?: number | null) {
  if (s == null || !Number.isFinite(s)) return "—";
  if (s < 60) return format(s, 2) + " s";
  const mins = Math.floor(s / 60);
  return mins < 60
    ? mins + "m " + Math.floor(s % 60) + "s"
    : Math.floor(mins / 60) + "h " + (mins % 60) + "m";
}
export const title = (s: string) =>
  s
    .replaceAll("_", " ")
    .toLowerCase()
    .replace(/^./, (x) => x.toUpperCase());
export const time = (s?: string) =>
  s
    ? new Date(s).toLocaleString("en-US", {
        month: "short",
        day: "numeric",
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
        hour12: false,
      })
    : "—";
export function capacity(w: Worker) {
  const h = w.hardware_profile,
    eligible = w.health === "ONLINE" && !w.overloaded && w.dataset_execution;
  const cpu =
    h?.logical_cores != null && h.cpu_utilization_percent != null
      ? Math.min(
          w.cpu_slots,
          h.limits.cpu_slots,
          h.logical_cores * (1 - h.cpu_utilization_percent / 100),
        )
      : null;
  const ram =
    h?.ram_available_bytes != null
      ? Math.min(
          w.memory_mib * 1048576,
          h.limits.memory_mib * 1048576,
          Number(h.ram_available_bytes),
        )
      : null;
  return { eligible, cpu, ram };
}
export function ramUsed(h?: Hardware) {
  return h?.ram_available_bytes != null && Number(h.ram_total_bytes) > 0
    ? 100 * (1 - Number(h.ram_available_bytes) / Number(h.ram_total_bytes))
    : null;
}
export const enabled = (w: Worker) =>
  ["ONLINE", "BUSY", "DRAINING", "DEGRADED"].includes(w.health);
export const message = (e: unknown) =>
  e instanceof Error ? e.message : "Unable to load this view.";
export class Failure extends Error {
  constructor(
    public code: number,
    msg: string,
  ) {
    super(msg);
  }
}
export async function request(
  path: string,
  token: string,
  init: RequestInit = {},
) {
  let res: Response;
  try {
    res = await fetch(base + path, {
      ...init,
      cache: "no-store",
      credentials: "omit",
      redirect: "error",
      referrerPolicy: "no-referrer",
      headers: {
        ...init.headers,
        ...(token ? { Authorization: "Bearer " + token } : {}),
      },
    });
  } catch {
    throw new Failure(
      0,
      "Controller unreachable. Check that GRID is running on port 55052.",
    );
  }
  if (!res.ok) {
    const data = await res.json().catch(() => null);
    throw new Failure(
      res.status,
      res.status === 401
        ? "Operator token rejected. Check your token and reconnect."
        : data?.error?.message || "Controller returned HTTP " + res.status,
    );
  }
  return res;
}
export async function get<T>(
  path: string,
  token: string,
  signal?: AbortSignal,
): Promise<T> {
  const res = await request(path, token, {
    signal: signal
      ? AbortSignal.any([signal, AbortSignal.timeout(9000)])
      : AbortSignal.timeout(9000),
  });
  return res.json();
}

// Each connection owns its own subscription. Coalesce busy clusters, retry on
// visibility changes and reconcile periodically even if notifications are lost.
function useEvents(token: string) {
  const [revision, set] = useState(0);
  const refresh = useCallback(() => set((x) => x + 1), []);
  useEffect(() => {
    if (!token) return;
    const abort = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined,
      retry: ReturnType<typeof setTimeout>;
    async function watch() {
      try {
        const res = await request("/v1/console/events", token, {
          signal: abort.signal,
        });
        const reader = res
          .body!.pipeThrough(new TextDecoderStream())
          .getReader();
        let buffer = "";
        while (!abort.signal.aborted) {
          const { value, done } = await reader.read();
          if (done) break;
          buffer += value;
          const frames = buffer.split("\n\n");
          buffer = frames.pop() || "";
          if (
            frames.some((f) => f.includes("data: refresh")) &&
            !timer &&
            !document.hidden
          ) {
            timer = setTimeout(() => {
              timer = undefined;
              refresh();
            }, 600);
          }
        }
      } catch (e) {
        if (e instanceof Failure && e.code === 401) return;
      }
      if (!abort.signal.aborted) retry = setTimeout(watch, 4000);
    }
    void watch();
    return () => {
      abort.abort();
      clearTimeout(timer);
      clearTimeout(retry);
    };
  }, [token, refresh]);
  return { revision, refresh };
}

export function useRead<T>(
  path: string,
  token: string,
  revision: number,
  interval = 8000,
) {
  const [state, set] = useState<{
    key: string;
    data?: T;
    error?: string;
    code?: number;
  }>({ key: "" });
  const [loading, busy] = useState(false);
  const key = path;
  const trigger = useRef<() => void>(() => {});
  useEffect(() => {
    if (!path) return;
    const abort = new AbortController();
    let timer: ReturnType<typeof setTimeout>,
      active = false,
      pending = false;
    async function read() {
      if (document.hidden || abort.signal.aborted) return;
      if (active) {
        pending = true;
        return;
      }
      active = true;
      clearTimeout(timer);
      busy(true);
      try {
        const data = await get<T>(path, token, abort.signal);
        if (!abort.signal.aborted) set({ key, data });
      } catch (e) {
        if (!abort.signal.aborted)
          set((old) => ({
            key,
            error: message(e),
            code: e instanceof Failure ? e.code : -1,
            data:
              old.key === key && !(e instanceof Failure && e.code === 401)
                ? old.data
                : undefined,
          }));
      } finally {
        active = false;
        if (!abort.signal.aborted) {
          busy(false);
          if (pending) {
            pending = false;
            timer = setTimeout(read, 0);
          } else if (interval) timer = setTimeout(read, interval);
        }
      }
    }
    const kick = () => {
      void read();
    };
    trigger.current = kick;
    document.addEventListener("visibilitychange", kick);
    return () => {
      abort.abort();
      clearTimeout(timer);
      trigger.current = () => {};
      document.removeEventListener("visibilitychange", kick);
    };
  }, [path, key, token, interval]);
  useEffect(() => {
    trigger.current();
  }, [path, token, revision, interval]);
  return { ...(state.key === key ? state : {}), loading };
}

export function useCluster(token: string, job: string) {
  const { revision, refresh: reconcile } = useEvents(token);
  // Image inventories and static approvals do not change on every lease.
  // Keep manual refresh immediate without polling the fleet on each event.
  const [manual, bump] = useState(0);
  const refresh = useCallback(() => {
    bump((n) => n + 1);
    reconcile();
  }, [reconcile]);
  const snapshot = useRead<Snapshot>(
    token ? "/v1/console/overview" + (job ? "?job=" + job : "") : "",
    token,
    revision,
  );
  const feed = useRead<Job[]>(token ? "" : "/jobs", "", revision, 5000);
  const read = token ? snapshot : feed;
  const status = read.error
    ? read.code === 0
      ? "Disconnected"
      : read.code === 401
        ? "Access denied"
        : "Error"
    : !read.data
      ? "Connecting"
      : token
        ? "Connected"
        : "Read only";
  return {
    token,
    refresh,
    manual,
    revision,
    status,
    data: snapshot.data,
    jobs: snapshot.data?.jobs || feed.data || [],
    error: read.error,
    loading: read.loading,
  };
}
export type Cluster = ReturnType<typeof useCluster> & { connect: () => void };
