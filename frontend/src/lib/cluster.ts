/**
 * Cluster API types + status/step mirrors of frontend/js/constants.js
 * (same maps, so badges and progress steps render identically).
 */

import type { InspectMetrics } from "@/lib/inspect";

export interface ClusterNode {
  name?: string;
  Name?: string;
  role?: string;
  Role?: string;
  ip?: string;
  IP?: string;
  origin?: string;
  hostId?: string;
}

export interface ClusterPoolConfig {
  Count?: number;
  count?: number;
}

export interface ClusterProvisionConfig {
  ControlVIP?: string;
  KubernetesVersion?: string;
  PodCIDR?: string;
  CNI?: string;
  [key: string]: unknown;
}

export interface ClusterConfig {
  ControlPlane?: ClusterPoolConfig;
  Worker?: ClusterPoolConfig;
  LB?: ClusterPoolConfig;
  Provision?: ClusterProvisionConfig;
  [key: string]: unknown;
}

export interface ClusterRecord {
  id: string;
  name: string;
  domain?: string;
  platform?: string;
  status?: string;
  effectiveStatus?: string;
  /** Percent of the running lifecycle/app job (display only, set by the list API). */
  jobProgress?: number;
  createdAt?: string;
  kubeconfig?: string;
  vulnScanIntervalMinutes?: number;
  nodes?: ClusterNode[];
  config?: ClusterConfig;
  pluginConn?: Record<string, unknown>;
}

export interface ClusterPower {
  total: number;
  running: number;
  stopped: number;
  status?: string;
  nodes?: Record<string, string>;
}

export interface ClusterJobStatus {
  id?: string;
  state?: string;
  action?: string;
  appId?: string;
  progress?: number;
  stage?: string;
  logs?: string[];
  cluster?: string;
}


export interface QuickNodeLive {
  name: string;
  roles: string;
  internalIP: string;
  status: string;
  cpuCapacity?: string;
  memoryCapacity?: string;
  gpuAllocatable?: number;
  gpuAllocated?: number;
}

export interface QuickNodeStored {
  Name: string;
  Role: string;
  IP: string;
}

export interface QuickInspect {
  name?: string;
  healthy?: boolean;
  status?: string;
  k8sVersion?: string;
  targetK8sVersion?: string;
  totalCPUs?: number;
  totalRAMMB?: number;
  controlVIP?: string;
  podCIDR?: string;
  platform?: string;
  nodes?: QuickNodeStored[];
  liveNodeStats?: QuickNodeLive[];
  /** Live apiserver/kubelet metrics when the cluster was reachable. */
  metrics?: InspectMetrics;
}

export const CLUSTER_STATUS = {
  REGISTERED: "registered",
  PROVISIONING: "provisioning",
  READY: "ready",
  RUNNING: "running",
  STOPPED: "stopped",
  DEGRADED: "degraded",
  CLEANED: "cleaned",
  RECONFIGURING: "reconfiguring",
  DESTROYING: "destroying",
  FAILED: "failed",
  CANCELLED: "cancelled",
  UNKNOWN: "unknown",
} as const;

const VALID_BADGE_STATUSES = new Set<string>(Object.values(CLUSTER_STATUS));

export const ACTION_TO_BADGE: Record<string, string> = {
  deploy: CLUSTER_STATUS.PROVISIONING,
  reconfigure: CLUSTER_STATUS.RECONFIGURING,
  destroy: CLUSTER_STATUS.DESTROYING,
  clean: CLUSTER_STATUS.DESTROYING,
  start: CLUSTER_STATUS.RUNNING,
  stop: CLUSTER_STATUS.RUNNING,
  "add-node": CLUSTER_STATUS.PROVISIONING,
  "remove-node": CLUSTER_STATUS.DESTROYING,
  "k8s-upgrade": CLUSTER_STATUS.RECONFIGURING,
  update: CLUSTER_STATUS.RUNNING,
  "vuln-scan": CLUSTER_STATUS.RUNNING,
};

export const STATUS_LABEL_KEYS: Record<string, string> = {
  registered: "common.registered",
  provisioning: "common.provisioning",
  ready: "common.ready.2",
  running: "common.running",
  stopped: "common.stopped",
  degraded: "common.degraded",
  reconfiguring: "common.reconfiguring",
  destroying: "common.destroying",
  failed: "common.failed",
  unknown: "nodes.unknown",
  cleaned: "common.cleaned",
  completed: "common.completed",
  cancelled: "common.cancelled",
  idle: "common.idle",
  deploy: "common.deploy",
  clean: "common.clean",
  destroy: "common.destroy",
  start: "common.start",
  stop: "common.stop",
  reboot: "common.reboot",
  "add-node": "common.add.node",
  "remove-node": "common.remove.node",
  install: "common.install",
  update: "common.update.action",
  "vuln-scan": "common.vuln.scan",
  "k8s-upgrade": "common.k8s.upgrade",
};

export function normalizeStatus(status: string | undefined | null): string {
  return String(status || "").trim().toLowerCase();
}

/** Helm release status -> badge status (deployed = ready, anything
 *  else - pending, failed, uninstalling - renders as the running/blue
 *  badge with the raw status as its label, like the Apps tab). */
export function appReleaseBadgeStatus(status: string | undefined | null): string {
  const s = String(status ?? "").toLowerCase();
  if (s === "deployed") return CLUSTER_STATUS.READY;
  if (s === "failed") return CLUSTER_STATUS.FAILED;
  return CLUSTER_STATUS.RUNNING;
}

export function statusLabelKey(value: string | undefined | null): string | null {
  return STATUS_LABEL_KEYS[normalizeStatus(value)] ?? null;
}

export function getBadgeStatus(status: string | undefined | null, isRunning = false): string {
  if (isRunning) return CLUSTER_STATUS.RUNNING;
  const normalized = normalizeStatus(status);
  return VALID_BADGE_STATUSES.has(normalized) ? normalized : CLUSTER_STATUS.UNKNOWN;
}

/** Mirror of resolveClusterBadge in constants.js. */
export function resolveClusterBadge(
  clusterStatus: string | undefined,
  taskStatus: ClusterJobStatus | undefined,
  isRunning = false,
): { label: string; badgeStatus: string } {
  if (isRunning) {
    const action = normalizeStatus(taskStatus?.action);
    return {
      label: action || CLUSTER_STATUS.RUNNING,
      badgeStatus: ACTION_TO_BADGE[action] || CLUSTER_STATUS.RUNNING,
    };
  }
  const label = clusterStatus || CLUSTER_STATUS.UNKNOWN;
  return { label, badgeStatus: getBadgeStatus(label, false) };
}

export interface ActionStep {
  label: string;
  threshold: number;
}

export const ACTION_STEPS: Record<string, ActionStep[]> = {
  deploy: [
    { label: "cluster.1.init", threshold: 5 },
    { label: "cluster.2.create.vms", threshold: 25 },
    { label: "cluster.3.resolve.ips", threshold: 55 },
    { label: "cluster.4.bootstrap.k8s", threshold: 75 },
    { label: "cluster.5.ready", threshold: 100 },
  ],
  clean: [
    { label: "cluster.1.init", threshold: 5 },
    { label: "common.2.reset.control.plane", threshold: 30 },
    { label: "common.3.reset.workers", threshold: 60 },
    { label: "common.4.flush.cni.rules", threshold: 85 },
    { label: "common.5.cleaned", threshold: 100 },
  ],
  reconfigure: [
    { label: "common.1.save.config", threshold: 5 },
    { label: "common.2.reset.old.k8s", threshold: 25 },
    { label: "common.3.install.packages", threshold: 50 },
    { label: "cluster.4.bootstrap.k8s", threshold: 75 },
    { label: "cluster.5.ready", threshold: 100 },
  ],
  destroy: [
    { label: "cluster.1.init", threshold: 5 },
    { label: "common.2.stop.nodes", threshold: 25 },
    { label: "common.3.delete.vms", threshold: 55 },
    { label: "common.4.cleanup.state", threshold: 85 },
    { label: "common.5.destroyed", threshold: 100 },
  ],
  start: [
    { label: "cluster.1.init", threshold: 10 },
    { label: "common.2.check.vms", threshold: 30 },
    { label: "common.3.power.on.nodes", threshold: 60 },
    { label: "common.4.sync.status", threshold: 85 },
    { label: "cluster.5.ready", threshold: 100 },
  ],
  stop: [
    { label: "cluster.1.init", threshold: 10 },
    { label: "common.2.check.vms", threshold: 30 },
    { label: "common.3.power.off.nodes", threshold: 60 },
    { label: "common.4.sync.status", threshold: 85 },
    { label: "common.5.stopped", threshold: 100 },
  ],
  "add-node": [
    { label: "cluster.1.init", threshold: 5 },
    { label: "common.2.create.vm", threshold: 25 },
    { label: "common.3.resolve.ip", threshold: 55 },
    { label: "common.4.join.cluster", threshold: 75 },
    { label: "cluster.5.ready", threshold: 100 },
  ],
  "remove-node": [
    { label: "cluster.1.init", threshold: 10 },
    { label: "common.2.drain.node", threshold: 30 },
    { label: "common.3.delete.vm", threshold: 65 },
    { label: "common.4.sync.status", threshold: 85 },
    { label: "common.5.removed", threshold: 100 },
  ],
  "k8s-upgrade": [
    { label: "cluster.1.init", threshold: 5 },
    { label: "cluster.2.upgrade.primary.cp", threshold: 25 },
    { label: "cluster.3.upgrade.control.planes", threshold: 50 },
    { label: "cluster.4.upgrade.workers", threshold: 80 },
    { label: "cluster.5.ready", threshold: 100 },
  ],
  "vuln-scan": [
    { label: "cluster.1.init", threshold: 5 },
    { label: "vuln.2.collect.images", threshold: 15 },
    { label: "vuln.3.scan.images", threshold: 30 },
    { label: "vuln.4.summarize", threshold: 85 },
    { label: "cluster.5.ready", threshold: 100 },
  ],
};

/** Node count + breakdown, mirroring getNodeBreakdown in list.js. */
export function getNodeBreakdown(cluster: ClusterRecord): { total: number; breakdown: string } {
  const nodes = cluster.nodes || [];
  if (nodes.length > 0) {
    const cp = nodes.filter((n) => /control-plane|master|cp/i.test(n.Role || n.role || "")).length;
    const lb = nodes.filter((n) => /lb|loadbalancer/i.test(n.Role || n.role || "")).length;
    const wk = Math.max(0, nodes.length - cp - lb);
    return { total: nodes.length, breakdown: `${cp} CP · ${wk} W${lb > 0 ? ` · ${lb} LB` : ""}` };
  }
  const cp = cluster.config?.ControlPlane?.Count ?? 0;
  const wk = cluster.config?.Worker?.Count ?? 0;
  const lb = cluster.config?.LB?.Count ?? 0;
  return { total: cp + wk + lb, breakdown: `${cp} CP · ${wk} W${lb > 0 ? ` · ${lb} LB` : ""}` };
}

export function clusterRef(c: ClusterRecord): string {
  return c.id || c.name;
}
