export type Settings = {
  address: string;
  image: string;
  cpu: number;
  ram: number;
  tasks: number;
  charging: boolean;
  share_gpu?: boolean;
  minimum: number;
  drain: number;
  runtime_cache_mib: number;
};
export const categories = {
  "": "Dataset processing",
  python: "Python",
  native: "C and C++",
  java: "Java",
  build: "Software builds",
  video: "Video processing",
  scientific: "Scientific computing",
};
export type Category = keyof typeof categories;
export type RuntimeProfile = {
  kind: string;
  image_id: string;
  status: string;
  version?: string;
  size_bytes?: number;
  image_architecture?: string;
};
export type Snapshot = {
  settings: Settings;
  windows?: boolean;
  has_bundle?: boolean;
  setup?: {
    docker?: string;
    wsl?: boolean;
    login?: boolean | null;
    result?: string;
    tailnet?: string;
  };
  inbox?: {
    arch: string;
    requests: {
      id: string;
      digest: string;
      worker: string;
      category: Category;
      status: string;
      requested: string;
      decided?: string;
      revoked?: string;
      manifest?: unknown;
      config?: Record<string, unknown>;
    }[];
  } | null;
  download?: { bytes: number; total: number } | null;
  worker: string;
  bundle: string;
  mode:
    | ""
    | `setup-${string}`
    | "enroll"
    | "start"
    | `runtime-${string}`
    | "runtime-status"
    | "runtime-prepare"
    | "runtime-clean";
  connection: string;
  stopping: boolean;
  paused: boolean;
  power: string;
  battery: number | null;
  charging: boolean | null;
  task: null | {
    id: string;
    attempt?: string;
    operation: string;
    started: string;
    usage?: {
      stage: string;
      cpu_usec: number | null;
      memory_bytes: number | null;
    };
  };
  category: Category;
  runtime_dir: string;
  inventory: null | {
    profiles: RuntimeProfile[];
    used_bytes: number;
    limit_bytes: number;
  };
  gpus: null | { model?: string; vendor_id?: string }[];
  history: {
    id: string;
    operation: string;
    started: string;
    outcome: string;
  }[];
  error: string;
  hardware: {
    cpu: number | null;
    cores: number;
    model: string | null;
    used: number;
    total: number;
  };
  logs: { time: string; message: string; detail: string; task: string }[];
};
export const gib = (n: number) => (n / 2 ** 30).toFixed(1);
export const clock = (t: string) =>
  new Date(t).toLocaleTimeString([], { hour12: false });
export function status(s: Snapshot) {
  if (s.task) return "Executing remote work";
  if (s.stopping) return "Stopping worker";
  if (s.mode.startsWith("setup-")) return "Setting up · participation off";
  if (s.mode === "enroll") return "Enrolling worker";
  if (s.mode.startsWith("runtime-")) return "Managing runtime cache";
  if (!s.mode) return "Participation off";
  if (s.paused) return "Participation paused";
  if (s.connection !== "registered")
    return s.connection === "reconnecting" ? "Reconnecting" : "Connecting";
  if (s.power === "PAUSED") return "Resuming participation";
  if (s.power === "DRAINING" || s.power === "RESTRICTED")
    return "Waiting for power";
  return "Participation on";
}
