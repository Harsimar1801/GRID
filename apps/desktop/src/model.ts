export type Settings = {
  address: string;
  image: string;
  cpu: number;
  ram: number;
  tasks: number;
  charging: boolean;
  minimum: number;
  drain: number;
};
export type Snapshot = {
  settings: Settings;
  worker: string;
  bundle: string;
  mode: "" | "enroll" | "start";
  connection: string;
  stopping: boolean;
  paused: boolean;
  power: string;
  battery: number | null;
  charging: boolean | null;
  task: null | { id: string; operation: string; started: string };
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
  if (s.mode === "enroll") return "Enrolling worker";
  if (!s.mode) return "Participation off";
  if (s.paused) return "Participation paused";
  if (s.connection !== "registered")
    return s.connection === "reconnecting" ? "Reconnecting" : "Connecting";
  if (s.power === "PAUSED") return "Resuming participation";
  if (s.power === "DRAINING" || s.power === "RESTRICTED")
    return "Waiting for power";
  return "Participation on";
}
