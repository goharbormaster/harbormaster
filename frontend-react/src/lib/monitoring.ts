/** Types mirroring GET /api/monitoring/overview and the quick
 *  cluster summary's live metrics (internal/k8s ClusterMetrics). */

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
  /** Apiserver node capacity when the cluster was reachable. */
  liveCpu?: number;
  liveMemoryMB?: number;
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
