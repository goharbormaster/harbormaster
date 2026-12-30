/**
 * Cluster inspect API types (GET /api/clusters/{id}/inspect) +
 * memory helpers ported from legacy inspector/nodes.js.
 */

import { deepClone } from "@/lib/utils";

export interface InspectNode {
  name: string;
  status: string;
  roles: string;
  internalIP: string;
  cpuCapacity?: string;
  memoryCapacity?: string;
  /** Accelerator units available to / requested from the node (0 = no GPU). */
  gpuAllocatable?: number;
  gpuAllocated?: number;
  kubeletVersion?: string;
  unschedulable?: boolean;
}

export interface InspectResource {
  group: string;
  version: string;
  kind: string;
  name: string;
  namespaced: boolean;
  isCustom: boolean;
  [key: string]: unknown;
}

export interface K8sResourceObject {
  name: string;
  namespace?: string;
  kind: string;
  group?: string;
  version?: string;
  resource?: string;
  status?: string;
  age?: string;
  raw?: Record<string, unknown>;
  [key: string]: unknown;
}

export interface K8sObjectMeta {
  name?: string;
  namespace?: string;
  labels?: Record<string, string>;
  annotations?: Record<string, string>;
  managedFields?: unknown[];
  [key: string]: unknown;
}

export interface K8sRawObject {
  apiVersion?: string;
  kind?: string;
  metadata?: K8sObjectMeta;
  [key: string]: unknown;
}

/**
 * Deep clone of a raw API object with server-managed noise
 * (metadata.managedFields) stripped, ready for YAML display/editing.
 */
export function cleanK8sObject(raw: unknown): K8sRawObject {
  const clean = deepClone((raw ?? {}) as K8sRawObject);
  if (clean.metadata?.managedFields) delete clean.metadata.managedFields;
  return clean;
}

/** Resources whose pod logs can be streamed (see the logs dialog). */
export const LOGGABLE_RESOURCES = new Set([
  "pods",
  "deployments",
  "statefulsets",
  "daemonsets",
  "replicasets",
  "jobs",
]);

/** Query params identifying a resource in the dynamic-resource API. */
export function resourceParams(meta: InspectResource, namespace: string): URLSearchParams {
  return new URLSearchParams({
    group: meta.group || "",
    version: meta.version || "",
    resource: meta.name || "",
    namespaced: String(!!meta.namespaced),
    namespace: meta.namespaced ? namespace : "",
  });
}

export interface InspectMetrics {
  cpuPercent?: number;
  memPercent?: number;
  cpuUsedCores?: number;
  cpuTotalCores?: number;
  memUsedBytes?: number;
  memTotalBytes?: number;
  runningPods?: number;
  totalPods?: number;
  podCapacity?: number;
  gpuTotal?: number;
  gpuUsed?: number;
  gpuPercent?: number;
  /** DCGM telemetry when an nvidia-dcgm-exporter runs in the cluster. */
  gpuDevice?: GpuDeviceMetrics;
  source?: string;
}

/** Aggregate DCGM snapshot (internal/k8s GPUDeviceMetrics). */
export interface GpuDeviceMetrics {
  devices: number;
  utilPercent: number;
  memUsedMB: number;
  memTotalMB: number;
  tempC: number;
  powerW: number;
  smActivePercent: number;
  tensorActivePercent: number;
}

export interface InspectData {
  serverVersion?: string;
  platform?: string;
  readyzStatus?: string;
  resources?: InspectResource[];
  namespaces?: string[];
  nodes?: InspectNode[];
  metrics?: InspectMetrics;
}

export const INSPECTABLE_STATUSES = new Set(["ready", "running", "degraded", "reconfiguring"]);

const MEMORY_MULTIPLIERS: Record<string, number> = {
  "": 1,
  K: 1e3,
  M: 1e6,
  G: 1e9,
  T: 1e12,
  Ki: 1024,
  Mi: 1024 ** 2,
  Gi: 1024 ** 3,
  Ti: 1024 ** 4,
};

export function parseK8sMemoryBytes(raw: string | undefined): number | null {
  const str = String(raw || "").trim();
  const match = str.match(/^(\d+(?:\.\d+)?)\s*(Ki|Mi|Gi|Ti|K|M|G|T)?$/i);
  if (!match) return null;
  const val = parseFloat(match[1]);
  const unit = match[2] || "";
  return val * (MEMORY_MULTIPLIERS[unit] ?? 1);
}

export function formatK8sMemory(raw: string | undefined): string {
  const bytes = parseK8sMemoryBytes(raw);
  if (bytes === null) return String(raw || "").trim() || "—";
  const gb = bytes / 1e9;
  if (gb >= 1) {
    const rounded = Math.round(gb * 2) / 2;
    return `${Number.isInteger(rounded) ? rounded : rounded.toFixed(1)} GB`;
  }
  return `${Math.round(bytes / 1e6)} MB`;
}
