import type { JobRecord } from "./types";

export function formatStarted(iso: string | undefined, t: (k: string) => string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString();
  void t;
}

export function formatDuration(job: JobRecord): string {
  if (!job.finishedAt || !job.startedAt) return "";
  const secs = Math.round((new Date(job.finishedAt).getTime() - new Date(job.startedAt).getTime()) / 1000);
  if (Number.isNaN(secs) || secs < 0) return "";
  if (secs < 60) return `${secs}s`;
  const mins = Math.floor(secs / 60);
  if (mins < 60) return `${mins}m ${secs % 60}s`;
  const hrs = Math.floor(mins / 60);
  return `${hrs}h ${mins % 60}m`;
}

export function localMidnightISO(value: string, plusDays: number): string | null {
  const parts = value.split("-").map(Number);
  if (parts.length !== 3 || parts.some(Number.isNaN)) return null;
  return new Date(parts[0], parts[1] - 1, parts[2] + plusDays).toISOString();
}
