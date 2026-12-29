/** Types mirroring GET /api/monitoring/overview and the quick
 *  cluster summary's live metrics (internal/k8s ClusterMetrics). */

import { useQuery } from "@tanstack/react-query";
import { api } from "@/lib/api";

export interface MonitoringCluster {
  id: string;
  name: string;
  platform: string;
  status: string;
  domain: string;
  nodes: number;
  nodesByRole: Record<string, number>;
  nodesByOrigin: Record<string, number>;
  cpu: number;
  memoryMB: number;
  /** Summed VM pool accelerator count. */
  gpu?: number;
  /** Apiserver node capacity when the cluster was reachable. */
  liveCpu?: number;
  liveMemoryMB?: number;
  liveGpu?: number;
  autoscalerEnabled: boolean;
  createdAt?: string;
}

export interface MonitoringJobActionCount {
  action: string;
  state: string;
  count: number;
}

export interface MonitoringOverview {
  generatedAt: string;
  clusters: MonitoringCluster[];
  byStatus: Record<string, number>;
  byPlatform: Record<string, number>;
  byDomain: Record<string, number>;
  totalNodes: number;
  runningJobs: number;
  runningByAction: Record<string, number>;
  /** Stored metric-history retention in days (0 = off). */
  metricHistoryDays?: number;
  jobsByStatus: Record<string, number>;
  jobsByAction: MonitoringJobActionCount[];
  totalJobsScanned: number;
  domainsTotal: number;
  managedDomains: number;
  drydocks: { name: string; os: string; arch: string; builtin: boolean }[];
  barrelmen: { name: string; os: string; arch: string; builtin: boolean }[];
}

export interface ClusterLiveMetrics {
  source?: string;
  cpuUsedCores?: number;
  cpuTotalCores?: number;
  cpuPercent?: number;
  memUsedBytes?: number;
  memTotalBytes?: number;
  memPercent?: number;
  runningPods?: number;
  totalPods?: number;
  podCapacity?: number;
  /** Accelerator count advertised by the nodes and requested by Pods. */
  gpuTotal?: number;
  gpuUsed?: number;
  gpuPercent?: number;
  /** DCGM telemetry when an nvidia-dcgm-exporter runs in the cluster. */
  gpuDevice?: import("./inspect").GpuDeviceMetrics;
}

export interface LiveNodeStat {
  name: string;
  status?: string;
  roles?: string;
  internalIP?: string;
  unschedulable?: boolean;
  kubeletVersion?: string;
  cpuCapacity?: string;
  memoryCapacity?: string;
  gpuAllocatable?: number;
  gpuAllocated?: number;
  age?: string;
}

export interface QuickClusterSummary {
  id: string;
  name: string;
  domain?: string;
  platform?: string;
  status?: string;
  healthy?: boolean;
  totalCPUs?: number;
  totalRAMMB?: number;
  k8sVersion?: string;
  metrics?: ClusterLiveMetrics;
  liveNodeStats?: LiveNodeStat[];
}

/** One stored Monitoring history sample (GET /api/clusters/{id}/metrics/history). */
export interface MetricSample {
  clusterId: string;
  timestamp: string;
  cpuPercent: number;
  memPercent: number;
  pods?: number;
  /** Accelerator count and requested count at sample time (absent = none). */
  gpuTotal?: number;
  gpuUsed?: number;
  /** Accelerator device telemetry at sample time (absent = no exporter). */
  gpuUtilPercent?: number;
  gpuMemUsedMB?: number;
  gpuMemTotalMB?: number;
  gpuTempC?: number;
  gpuPowerW?: number;
  gpuSMActivePercent?: number;
  gpuTensorActivePercent?: number;
}

/** Trend range: short ones read the in-browser live buffer, long ones the server history. */
export interface MetricRange {
  id: string;
  label: string;
  minutes: number;
  server?: boolean;
}

/** Live ranges always offered (in-browser buffer). */
const BASE_RANGES: MetricRange[] = [
  { id: "5m", label: "5m", minutes: 5 },
  { id: "15m", label: "15m", minutes: 15 },
  { id: "30m", label: "30m", minutes: 30 },
  { id: "1h", label: "1h", minutes: 60 },
  { id: "2h", label: "2h", minutes: 120 },
  { id: "6h", label: "6h", minutes: 360, server: true },
  { id: "24h", label: "24h", minutes: 1440, server: true },
];

/** Day ranges appended when the store keeps that much history. */
const DAY_RANGES = [7, 14, 30, 60, 90];

/**
 * Trend ranges for the store's retention (days; undefined = the 7-day
 * default): the live ranges plus every day range the history can hold.
 */
export function metricRanges(retentionDays?: number): MetricRange[] {
  const max = retentionDays && retentionDays > 0 ? retentionDays : 7;
  return [
    ...BASE_RANGES,
    ...DAY_RANGES.filter((days) => days <= max).map((days) => ({
      id: `${days}d`,
      label: `${days}d`,
      minutes: days * 1440,
      server: true,
    })),
  ];
}

/** Default range list (7-day retention). */
export const METRIC_RANGES: MetricRange[] = metricRanges();

/**
 * Compact x-axis/tooltip timestamp: always the date, seconds only for
 * sub-day ranges (a multi-day window has no use for them).
 */
export function metricTimeLabel(ts: number, rangeMinutes: number): string {
  const d = new Date(ts);
  const date = d.toLocaleDateString([], { month: "short", day: "numeric" });
  const time = d.toLocaleTimeString(
    [],
    rangeMinutes >= 1440
      ? { hour: "2-digit", minute: "2-digit" }
      : { hour: "2-digit", minute: "2-digit", second: "2-digit" },
  );
  return `${date} ${time}`;
}

/**
 * Stored metric-history retention (days), shared by every range selector so
 * the Monitoring and cluster-info comboboxes offer the same ranges. Uses the
 * same query key and shape as MonitoringView's overview query (one cache
 * entry, no duplicate fetch when both are mounted).
 */
export function useMetricRetentionDays(): number | undefined {
  const q = useQuery<MonitoringOverview>({
    queryKey: ["monitoring-overview"],
    queryFn: () => api.get<MonitoringOverview>("/api/monitoring/overview"),
    staleTime: 60_000,
  });
  return q.data?.metricHistoryDays;
}

/** Aggregated capacity point (GET /api/monitoring/history). */
export interface MonitoringHistoryPoint {
  timestamp: string;
  cpu: number;
  memMB: number;
}

/** Memory in MB -> "N.N GB". */
export function fmtGB(mb: number): string {
  return `${(mb / 1024).toFixed(1)} GB`;
}

/** Short node-role labels for the compact breakdown text. */
const ROLE_ABBR: Record<string, string> = {
  "control-plane": "CP",
  worker: "W",
  lb: "LB",
};

/** Compact node-role breakdown ("3 CP · 2 W"). */
export function nodeBreakdownText(c: MonitoringCluster): string {
  return Object.entries(c.nodesByRole || {})
    .filter(([, n]) => n > 0)
    .map(([role, n]) => `${n} ${ROLE_ABBR[role] || role}`)
    .join(" · ");
}