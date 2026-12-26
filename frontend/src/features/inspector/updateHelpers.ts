export interface K8sOverview {
  currentVersion?: string;
  storedVersion?: string;
  upgradeSupported?: boolean;
}

export interface PlutoInfo {
  available?: boolean;
  version?: string;
  source?: string;
}

export interface PlutoFinding {
  kind?: string;
  name?: string;
  namespace?: string;
  filePath?: string;
  apiVersion?: string;
  removed?: boolean;
  removedIn?: string;
  deprecatedIn?: string;
  replacementApi?: string;
  catalogAppId?: string;
  catalogAppName?: string;
  release?: string;
  appNamespace?: string;
}

export interface PlutoScanData {
  available?: boolean;
  error?: string;
  version?: string;
  source?: string;
  items?: PlutoFinding[];
}

export interface UpdateAppRow {
  appId: string;
  appName?: string;
  kind?: string;
  release?: string;
  namespace?: string;
  installedVersion?: string;
  installedAppVersion?: string;
  latestVersion?: string;
  inCatalog?: boolean;
  updateAvailable?: boolean;
  note?: string;
}

export interface UpdatesOverview {
  k8s?: K8sOverview;
  pluto?: PlutoInfo;
  external?: boolean;
  apps?: UpdateAppRow[];
}

export function parseVer(v: string | undefined) {
  const m = /^v?(\d+)\.(\d+)(?:\.(\d+))?/.exec(String(v || "").trim());
  if (!m) return null;
  return { maj: Number(m[1]), min: Number(m[2]), pat: Number(m[3] || 0) };
}

export function cmpVer(a: string | undefined, b: string | undefined): number {
  const pa = parseVer(a);
  const pb = parseVer(b);
  if (!pa && !pb) return 0;
  if (!pa) return -1;
  if (!pb) return 1;
  if (pa.maj !== pb.maj) return pa.maj < pb.maj ? -1 : 1;
  if (pa.min !== pb.min) return pa.min < pb.min ? -1 : 1;
  if (pa.pat !== pb.pat) return pa.pat < pb.pat ? -1 : 1;
  return 0;
}

/**
 * Cluster Update tab (legacy inspector/update.js parity): in-place
 * kubeadm K8s upgrade guarded by an automatic Pluto scan (started
 * only when a newer target is selected), ack for removed
 * apiVersions, stepwise (one minor) enforcement, plus per-app
 * updates for Helm/Kustomize/manifest apps with job polling.
 */
