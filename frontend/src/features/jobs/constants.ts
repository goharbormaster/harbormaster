export const RESULT_BADGE: Record<string, string> = {
  completed: "ready",
  running: "running",
  failed: "failed",
  cancelled: "cancelled",
};

export const RESULT_LABEL: Record<string, string> = {
  completed: "cluster.completed",
  running: "jobs.running",
  failed: "cluster.failed",
  cancelled: "jobs.cancelled",
};

export const STATE_OPTIONS = [
  { value: "", labelKey: "jobs.all.results" },
  { value: "running", labelKey: "jobs.running" },
  { value: "completed", labelKey: "cluster.completed" },
  { value: "failed", labelKey: "cluster.failed" },
  { value: "cancelled", labelKey: "jobs.cancelled" },
] as const;

export const PER_PAGE_OPTIONS = ["10", "25", "50", "100"];

export const SORT_FIELDS = [
  { field: "cluster", labelKey: "jobs.cluster" },
  { field: "domain", labelKey: "jobs.domain" },
  { field: "user", labelKey: "jobs.user" },
  { field: "action", labelKey: "jobs.action" },
  { field: "state", labelKey: "jobs.result" },
  { field: "startedAt", labelKey: "jobs.started" },
] as const;

