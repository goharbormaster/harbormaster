/**
 * Create-cluster payload types + builder, ported from legacy
 * frontend/js/cluster/deploy_payload.js (same wire shape:
 * PascalCase pools/provision, pluginConn {conn, additional}).
 */

import { deepClone, pick } from "@/lib/utils";

export interface SchemaFieldOption {
  value?: string;
  label?: string;
}

export interface SchemaField {
  key: string;
  label?: string;
  labels?: Record<string, string>;
  description?: string;
  descriptions?: Record<string, string>;
  hint?: string;
  hints?: Record<string, string>;
  type?: string;
  required?: boolean;
  placeholder?: string;
  default?: string | number | boolean;
  options?: (string | SchemaFieldOption)[];
  /** Per-node target: "network" | "disk" (perNodeSchema entries). */
  target?: string;
}

export interface DrydockInfo {
  name: string;
  connSchema?: SchemaField[];
  additionalSchema?: SchemaField[];
  perNodeSchema?: SchemaField[];
  settingsSchema?: SchemaField[];
  description?: string;
  os?: string;
  arch?: string;
  sizeBytes?: number;
  [key: string]: unknown;
}

export interface DiskSpec {
  sizeMB: number;
  layout: "default" | "custom";
  manager: "lvm" | "parted";
  mountPoints: string[];
  /** Per-disk drydock params (Disk.DiskConfig by schema key). */
  params: Record<string, string>;
}

/** One network interface: desired IP + drydock params (NetworkConfig). */
export interface NetworkSpec {
  ip: string;
  params: Record<string, string>;
}

/** One catalog app to install after the cluster deploys. */
export interface InstallAppSpec {
  appId: string;
  fields?: Record<string, string>;
  valuesYaml?: string;
}

/** Per-pool GPU request (mirrors model.GPUConfig). Count is per node. */
export interface GPUSpec {
  count: number;
  vendor: string; // nvidia | amd | intel | other
  type: string;
  /** NoSchedule taint harbormaster.io/gpu on the nodes (default on). */
  taint: boolean;
  /** Drydock "gpu"-target per-node fields by key (GPUConfig.Device). */
  params: Record<string, string>;
}

export interface PoolSpec {
  count: number;
  cpu: number;
  ram: number;
  disks: DiskSpec[];
  networks: NetworkSpec[];
  gpu?: GPUSpec;
}

export const GPU_VENDORS = ["nvidia", "amd", "intel", "other"] as const;

/** Per-cluster node autoscaler config (mirrors model.NodeAutoscalerConfig). */
export interface NodeAutoscalerSpec {
  enabled: boolean;
  minWorkers: number;
  maxWorkers: number; // 0 = unlimited
  scaleDownEnabled: boolean;
  pendingThresholdMinutes: number;
  cooldownMinutes: number;
  scaleUpUtilizationPercent: number;
  scaleDownUtilizationPercent: number;
}

/** Per-cluster apiserver OIDC config (mirrors model.ClusterOIDCConfig). */
export interface ClusterOIDCSpec {
  enabled: boolean;
  issuerUrl: string;
  clientId: string;
  usernameClaim: string;
  groupsClaim: string;
  /** Builtin oidc-type provider app id ("" = manual values). */
  providerAppId: string;
  /** Extra provider-schema field values, keyed by field key. */
  providerFields: Record<string, string>;
}

/** Per-cluster apiserver webhook auth (mirrors model.ClusterWebhookConfig). */
export interface ClusterWebhookSpec {
  enabled: boolean;
  url: string;
  caCertData: string;
  insecureSkipTlsVerify: boolean;
}

export const DEFAULT_CLUSTER_WEBHOOK: ClusterWebhookSpec = {
  enabled: false,
  url: "",
  caCertData: "",
  insecureSkipTlsVerify: false,
};

export const DEFAULT_CLUSTER_OIDC: ClusterOIDCSpec = {
  enabled: false,
  issuerUrl: "",
  clientId: "",
  usernameClaim: "preferred_username",
  groupsClaim: "groups",
  providerAppId: "",
  providerFields: {},
};

export const DEFAULT_NODE_AUTOSCALER: NodeAutoscalerSpec = {
  enabled: false,
  minWorkers: 0,
  maxWorkers: 0,
  scaleDownEnabled: false,
  pendingThresholdMinutes: 2,
  cooldownMinutes: 5,
  scaleUpUtilizationPercent: 85,
  scaleDownUtilizationPercent: 30,
};

/** Normalize a stored/defaults autoscaler object (either wire casing) into the spec. */
export function normalizeAutoscaler(raw: unknown): NodeAutoscalerSpec {
  const d = DEFAULT_NODE_AUTOSCALER;
  const num = (key: string, Key: string, dflt: number) => pick<number>(raw, key, Key) ?? dflt;
  return {
    enabled: pick<boolean>(raw, "enabled", "Enabled") ?? d.enabled,
    minWorkers: num("minWorkers", "MinWorkers", d.minWorkers),
    maxWorkers: num("maxWorkers", "MaxWorkers", d.maxWorkers),
    scaleDownEnabled:
      pick<boolean>(raw, "scaleDownEnabled", "ScaleDownEnabled") ?? d.scaleDownEnabled,
    pendingThresholdMinutes: num("pendingThresholdMinutes", "PendingThresholdMinutes", d.pendingThresholdMinutes),
    cooldownMinutes: num("cooldownMinutes", "CooldownMinutes", d.cooldownMinutes),
    scaleUpUtilizationPercent: num("scaleUpUtilizationPercent", "ScaleUpUtilizationPercent", d.scaleUpUtilizationPercent),
    scaleDownUtilizationPercent: num("scaleDownUtilizationPercent", "ScaleDownUtilizationPercent", d.scaleDownUtilizationPercent),
  };
}

/** Normalize a stored/defaults OIDC object (either wire casing) into the spec. */
export function normalizeOIDC(raw: unknown): ClusterOIDCSpec {
  const d = DEFAULT_CLUSTER_OIDC;
  return {
    enabled: pick<boolean>(raw, "enabled", "Enabled") ?? d.enabled,
    issuerUrl: pick<string>(raw, "issuerUrl", "IssuerURL") ?? d.issuerUrl,
    clientId: pick<string>(raw, "clientId", "ClientID") ?? d.clientId,
    usernameClaim: pick<string>(raw, "usernameClaim", "UsernameClaim") ?? d.usernameClaim,
    groupsClaim: pick<string>(raw, "groupsClaim", "GroupsClaim") ?? d.groupsClaim,
    providerAppId: pick<string>(raw, "providerAppId", "ProviderAppID") ?? d.providerAppId,
    providerFields: { ...(pick<Record<string, string>>(raw, "providerFields", "ProviderFields") ?? {}) },
  };
}

/** Normalize a stored/defaults webhook auth object (either wire casing) into the spec. */
export function normalizeWebhook(raw: unknown): ClusterWebhookSpec {
  const d = DEFAULT_CLUSTER_WEBHOOK;
  return {
    enabled: pick<boolean>(raw, "enabled", "Enabled") ?? d.enabled,
    url: pick<string>(raw, "url", "URL") ?? d.url,
    caCertData: pick<string>(raw, "caCertData", "CACertData") ?? d.caCertData,
    insecureSkipTlsVerify:
      pick<boolean>(raw, "insecureSkipTlsVerify", "InsecureSkipTLSVerify") ?? d.insecureSkipTlsVerify,
  };
}

export interface DefaultsResponse {
  platform?: string;
  pluginConn?: {
    conn?: Record<string, string>;
    Conn?: Record<string, string>;
    additional?: Record<string, string>;
    Additional?: Record<string, string>;
  };
  cluster?: DefaultsCluster;
  force?: boolean;
}

export interface DefaultsCluster {
  clusterName?: string;
  ClusterName?: string;
  clusterDomain?: string;
  ClusterDomain?: string;
  provision?: DefaultsProvision;
  Provision?: DefaultsProvision;
  controlPlane?: DefaultsPool;
  ControlPlane?: DefaultsPool;
  worker?: DefaultsPool;
  Worker?: DefaultsPool;
  lb?: DefaultsPool;
  LB?: DefaultsPool;
  nodeAutoscaler?: DefaultsAutoscaler;
  NodeAutoscaler?: DefaultsAutoscaler;
  oidc?: DefaultsOIDC;
  OIDC?: DefaultsOIDC;
  webhookAuth?: DefaultsWebhook;
  WebhookAuth?: DefaultsWebhook;
  [key: string]: unknown;
}

export interface DefaultsPool {
  count?: number;
  Count?: number;
  vmConfig?: DefaultsVM;
  VMConfig?: DefaultsVM;
}

export interface DefaultsVM {
  cpu?: number;
  CPU?: number;
  ram?: number;
  RAM?: number;
  template?: string;
  Template?: string;
  networks?: DefaultsNetwork[];
  Networks?: DefaultsNetwork[];
  gpu?: DefaultsGPU;
  GPU?: DefaultsGPU;
}

export interface DefaultsGPU {
  count?: number;
  Count?: number;
  vendor?: string;
  Vendor?: string;
  type?: string;
  Type?: string;
  taint?: boolean;
  Taint?: boolean;
  device?: Record<string, string>;
  Device?: Record<string, string>;
}

export interface DefaultsNetwork {
  ip?: string;
  IP?: string;
  networkConfig?: Record<string, string> | null;
  NetworkConfig?: Record<string, string> | null;
}

export interface DefaultsProvision {
  CNI?: string;
  CNIManifest?: string;
  CRI?: string;
  cri?: string;
  criFields?: Record<string, string>;
  CRIFields?: Record<string, string>;
  CSI?: string;
  csi?: string;
  csiFields?: Record<string, string>;
  CSIFields?: Record<string, string>;
  CSIValues?: string;
  csiValues?: string;
  GPU?: string;
  gpu?: string;
  gpuFields?: Record<string, string>;
  GPUFields?: Record<string, string>;
  GPUValues?: string;
  gpuValues?: string;
  KubernetesVersion?: string;
  ControlVIP?: string;
  PodCIDR?: string;
  SSHConfig?: { SSHUser?: string; SSHPassword?: string; SSHKey?: string; SSHPasswordQuartermasterID?: string; SSHKeyQuartermasterID?: string };
}

export interface DefaultsWebhook {
  enabled?: boolean;
  Enabled?: boolean;
  url?: string;
  URL?: string;
  caCertData?: string;
  CACertData?: string;
  insecureSkipTlsVerify?: boolean;
  InsecureSkipTLSVerify?: boolean;
}

export interface DefaultsOIDC {
  enabled?: boolean;
  Enabled?: boolean;
  issuerUrl?: string;
  IssuerURL?: string;
  clientId?: string;
  ClientID?: string;
  usernameClaim?: string;
  UsernameClaim?: string;
  groupsClaim?: string;
  GroupsClaim?: string;
  providerAppId?: string;
  ProviderAppID?: string;
  providerFields?: Record<string, string>;
  ProviderFields?: Record<string, string>;
}

export interface DefaultsAutoscaler {
  enabled?: boolean;
  Enabled?: boolean;
  minWorkers?: number;
  MinWorkers?: number;
  maxWorkers?: number;
  MaxWorkers?: number;
  scaleDownEnabled?: boolean;
  ScaleDownEnabled?: boolean;
  pendingThresholdMinutes?: number;
  PendingThresholdMinutes?: number;
  cooldownMinutes?: number;
  CooldownMinutes?: number;
  scaleUpUtilizationPercent?: number;
  ScaleUpUtilizationPercent?: number;
  scaleDownUtilizationPercent?: number;
  ScaleDownUtilizationPercent?: number;
}

/** One user-supplied node for an existing-VM deploy (name may be blank — generated at submit). */
export interface ExistingNodeSpec {
  name: string;
  ip: string;
  role: string; // "control-plane" | "worker" | "lb"
  /** Per-node SSH credential overrides (empty = inherit the
   *  cluster-global SSH credentials). sshKey is PEM content. */
  sshUser?: string;
  sshPassword?: string;
  sshKey?: string;
  /** Vault credential references (resolved server-side; plaintext
   *  fields above stay empty when a reference is set). */
  sshPasswordQuartermasterId?: string;
  sshKeyQuartermasterId?: string;
  /** UI source choice: "cluster" = inherit cluster SSH config
   *  (per-node fields ignored), "node" = use the fields above. */
  sshSource?: "cluster" | "node";
}

export interface CreateClusterForm {
  platform: string;
  /** Deploy onto already-existing VMs instead of creating them via a drydock. */
  existingMode: boolean;
  existingNodes: ExistingNodeSpec[];
  template: string;
  conn: Record<string, string>;
  additional: Record<string, string>;
  clusterName: string;
  clusterDomain: string;
  k8sVersion: string;
  forceRecreate: boolean;
  controlVIP: string;
  podCIDR: string;
  cni: string;
  cniManifest: string;
  cri: string;
  criFields: Record<string, string>;
  csi: string;
  csiFields: Record<string, string>;
  csiValues: string;
  gpu: string;
  gpuFields: Record<string, string>;
  gpuValues: string;
  sshUser: string;
  sshPassword: string;
  sshKey: string;
  sshPasswordQuartermasterId: string;
  sshKeyQuartermasterId: string;
  controlPlane: PoolSpec;
  worker: PoolSpec;
  lb: PoolSpec;
  nodeAutoscaler: NodeAutoscalerSpec;
  oidc: ClusterOIDCSpec;
  webhookAuth: ClusterWebhookSpec;
  /** Catalog apps installed once the cluster is up (blueprint app set). */
  installApps: InstallAppSpec[];
}

export const POOL_DEFS = [
  { key: "controlPlane", role: "control-plane", wireKey: "ControlPlane" },
  { key: "worker", role: "worker", wireKey: "Worker" },
  { key: "lb", role: "lb", wireKey: "LB" },
] as const;

export type PoolKey = (typeof POOL_DEFS)[number]["key"];

/** Disk validation mirroring validateDiskFields (per-pool mount checks). */
export function validateDisks(form: CreateClusterForm): { ok: true } | { ok: false; key: string; params?: Record<string, string> } {
  for (const def of POOL_DEFS) {
    const pool = form[def.key];
    const mounts = new Set<string>();
    for (const disk of pool.disks) {
      if (disk.layout !== "custom") continue;
      const values = disk.mountPoints.map((m) => m.trim());
      if (!values.length || values.some((v) => !v)) {
        return { ok: false, key: "cluster.disk.mountpoint.required" };
      }
      for (const mount of values) {
        if (!mount.startsWith("/") || mount === "/") {
          return { ok: false, key: "cluster.disk.mountpoint.invalid" };
        }
        if (mounts.has(mount)) {
          return { ok: false, key: "cluster.disk.mountpoint.duplicate", params: { path: mount } };
        }
        mounts.add(mount);
      }
    }
  }
  return { ok: true };
}

/** Sizing summary totals (MB source, GB formatting) — port of calculateSizingSummary. */
export function sizingTotals(form: CreateClusterForm) {
  let totalNodes = 0;
  let totalCPU = 0;
  let totalRAMMB = 0;
  let totalDisksMB = 0;
  for (const def of POOL_DEFS) {
    const pool = form[def.key];
    const count = Math.max(0, Number(pool.count) || 0);
    const cpu = Math.max(0, Number(pool.cpu) || 0);
    const ram = Math.max(0, Number(pool.ram) || 0);
    const poolDisksMB = pool.disks.reduce((sum, d) => sum + (Number(d.sizeMB) || 0), 0);
    totalNodes += count;
    totalCPU += count * cpu;
    totalRAMMB += count * ram;
    totalDisksMB += count * poolDisksMB;
  }
  return {
    count: totalNodes,
    cpu: totalCPU,
    ramGB: (totalRAMMB / 1024).toFixed(1),
    diskGB: (totalDisksMB / 1024).toFixed(1),
  };
}

/**
 * Build the POST /api/clusters payload from the form + defaults
 * base, mirroring buildCreateClusterPayload.
 */
export function buildCreateClusterPayload(
  base: DefaultsResponse,
  form: CreateClusterForm,
): Record<string, unknown> {
  // eslint-disable-next-line @typescript-eslint/no-explicit-any -- dynamic server payload, shape owned by the API
  const payload = deepClone(base || {}) as Record<string, any>;
  // eslint-disable-next-line @typescript-eslint/no-explicit-any -- dynamic server payload, shape owned by the API
  const cluster: Record<string, any> = payload.cluster || {};
  payload.cluster = cluster;

  if (form.platform) payload.platform = form.platform;

  payload.pluginConn = {
    conn: { ...form.conn },
    additional: { ...form.additional },
  };
  payload.force = form.forceRecreate;

  // Apps to install after the deploy succeeds (requires apps:install).
  payload.apps = (form.installApps ?? []).map((a) => ({
    appId: a.appId,
    ...(a.fields && Object.keys(a.fields).length ? { fields: { ...a.fields } } : {}),
    ...(a.valuesYaml ? { valuesYaml: a.valuesYaml } : {}),
  }));

  const clusterName = form.clusterName.trim();
  cluster.ClusterName = clusterName;
  cluster.ClusterDomain = form.clusterDomain.trim();

  const template = form.template.trim();

  for (const def of POOL_DEFS) {
    const poolSpec = form[def.key];
    // eslint-disable-next-line @typescript-eslint/no-explicit-any -- dynamic server payload, shape owned by the API
    const pool: Record<string, any> = cluster[def.wireKey] || {};
    const disks = poolSpec.disks
      .map((d) => {
        const sizeMB = Number(d.sizeMB) || 0;
        const disk: Record<string, unknown> = { SizeGB: Math.round(sizeMB / 1024) };
        if (d.layout === "custom") {
          disk.Layout = "custom";
          disk.DiskManager = d.manager || "lvm";
          disk.MountPoints = d.mountPoints.map((m) => m.trim()).filter(Boolean);
        }
        const params = d.params ?? {};
        if (Object.keys(params).length > 0) {
          disk.DiskConfig = { ...params };
        }
        return disk;
      })
      .filter((d) => (d.SizeGB as number) > 0);

    const networks = (poolSpec.networks ?? []).map((n) => ({
      IP: n.ip.trim(),
      ...(n.params && Object.keys(n.params).length > 0
        ? { NetworkConfig: { ...n.params } }
        : {}),
    }));

    pool.Role = def.role;
    pool.Count = Math.max(0, Number(poolSpec.count) || 0);
    pool.VMConfig = {
      ...(pool.VMConfig || {}),
      CPU: Math.max(0, Number(poolSpec.cpu) || 0),
      RAM: Math.max(0, Number(poolSpec.ram) || 0),
      Disks: disks,
      Networks: networks,
      Template: template,
    };
    const gpu = poolSpec.gpu;
    if (gpu && Number(gpu.count) > 0) {
      pool.VMConfig.GPU = {
        Count: Math.max(1, Number(gpu.count) || 1),
        Vendor: gpu.vendor || "nvidia",
        Type: gpu.type?.trim() || "",
        Taint: gpu.taint,
        Device: { ...(gpu.params ?? {}) },
      };
    } else {
      delete pool.VMConfig.GPU;
    }
    cluster[def.wireKey] = pool;
  }

  cluster.WebhookAuth = {
    Enabled: form.webhookAuth.enabled,
    URL: form.webhookAuth.url.trim(),
    CACertData: form.webhookAuth.caCertData,
    InsecureSkipTLSVerify: form.webhookAuth.insecureSkipTlsVerify,
  };

  cluster.OIDC = {
    Enabled: form.oidc.enabled,
    IssuerURL: form.oidc.issuerUrl.trim(),
    ClientID: form.oidc.clientId.trim(),
    UsernameClaim: form.oidc.usernameClaim.trim(),
    GroupsClaim: form.oidc.groupsClaim.trim(),
    ProviderAppID: form.oidc.providerAppId || undefined,
    ProviderFields:
      form.oidc.providerAppId && Object.keys(form.oidc.providerFields || {}).length
        ? { ...form.oidc.providerFields }
        : undefined,
  };

  cluster.NodeAutoscaler = {
    Enabled: form.nodeAutoscaler.enabled,
    MinWorkers: Math.max(0, Number(form.nodeAutoscaler.minWorkers) || 0),
    MaxWorkers: Math.max(0, Number(form.nodeAutoscaler.maxWorkers) || 0),
    ScaleDownEnabled: form.nodeAutoscaler.scaleDownEnabled,
    PendingThresholdMinutes: Math.max(0, Number(form.nodeAutoscaler.pendingThresholdMinutes) || 0),
    CooldownMinutes: Math.max(0, Number(form.nodeAutoscaler.cooldownMinutes) || 0),
    ScaleUpUtilizationPercent: Math.max(0, Number(form.nodeAutoscaler.scaleUpUtilizationPercent) || 0),
    ScaleDownUtilizationPercent: Math.max(0, Number(form.nodeAutoscaler.scaleDownUtilizationPercent) || 0),
  };

  if (form.existingMode) {
    payload.platform = "existing";
    payload.pluginConn = { conn: {}, additional: {} };
    const counters: Record<string, number> = {};
    const counts: Record<string, number> = { controlPlane: 0, worker: 0, lb: 0 };
    const shortRole = (role: string) =>
      role === "control-plane" ? "cp" : role === "lb" ? "lb" : "worker";
    payload.existingNodes = (form.existingNodes ?? []).map((n) => {
      const role = n.role || "worker";
      counters[role] = (counters[role] ?? 0) + 1;
      if (role === "control-plane") counts.controlPlane++;
      else if (role === "lb") counts.lb++;
      else counts.worker++;
      const domain = form.clusterDomain.trim();
      const generated = `${clusterName}-${shortRole(role)}-${String(counters[role]).padStart(2, "0")}${domain ? "." + domain : ""}`;
      return {
        name: n.name.trim() || generated,
        IP: n.ip.trim(),
        role,
        ...(n.sshSource === "node" && n.sshUser?.trim() ? { sshUser: n.sshUser.trim() } : {}),
        ...(n.sshSource === "node" && n.sshPasswordQuartermasterId ? { sshPasswordQuartermasterId: n.sshPasswordQuartermasterId } : {}),
        ...(n.sshSource === "node" && !n.sshPasswordQuartermasterId && n.sshPassword ? { sshPassword: n.sshPassword } : {}),
        ...(n.sshSource === "node" && n.sshKeyQuartermasterId ? { sshKeyQuartermasterId: n.sshKeyQuartermasterId } : {}),
        ...(n.sshSource === "node" && !n.sshKeyQuartermasterId && n.sshKey?.trim() ? { sshKey: n.sshKey.trim() } : {}),
      };
    });
    for (const def of POOL_DEFS) {
      const pool = cluster[def.wireKey];
      if (pool) pool.Count = counts[def.key] ?? 0;
    }
  }

  const prevProvision = cluster.Provision || {};
  cluster.Provision = {
    ...prevProvision,
    ControlVIP: form.controlVIP.trim(),
    PodCIDR: form.podCIDR.trim(),
    KubeconfigOut: `${clusterName}.yaml`,
    CNI: form.cni || "flannel",
    CNIManifest: form.cniManifest.trim(),
    CRI: form.cri || "containerd",
    ...(form.criFields && Object.keys(form.criFields).length
      ? { criFields: { ...form.criFields } }
      : {}),
    CSI: form.csi || "",
    ...(form.csiFields && Object.keys(form.csiFields).length
      ? { csiFields: { ...form.csiFields } }
      : {}),
    CSIValues: form.csiValues,
    GPU: form.gpu || "",
    ...(form.gpuFields && Object.keys(form.gpuFields).length
      ? { gpuFields: { ...form.gpuFields } }
      : {}),
    GPUValues: form.gpuValues,
    KubernetesVersion: form.k8sVersion || "v1.35",
    SSHConfig: {
      ...(prevProvision.SSHConfig || {}),
      SSHUser: form.sshUser.trim(),
      SSHPassword: form.sshPasswordQuartermasterId ? "" : form.sshPassword,
      SSHKey: form.sshKeyQuartermasterId ? "" : form.sshKey,
      SSHPasswordQuartermasterID: form.sshPasswordQuartermasterId || "",
      SSHKeyQuartermasterID: form.sshKeyQuartermasterId || "",
    },
  };

  return payload;
}

/** Apply /api/defaults to a fresh form (port of applyDefaultsToForm). */
function gpuSpec(g: DefaultsGPU | undefined): Pick<PoolSpec, "gpu"> {
  const count = g?.count ?? g?.Count ?? 0;
  if (!g || count <= 0) return {};
  const taint = g.taint ?? g.Taint;
  return {
    gpu: {
      count: Math.max(1, count),
      vendor: g.vendor ?? g.Vendor ?? "nvidia",
      type: g.type ?? g.Type ?? "",
      taint: taint === undefined ? true : !!taint,
      params: { ...(g.device ?? g.Device ?? {}) },
    },
  };
}

export function formFromDefaults(data: DefaultsResponse | undefined): Partial<CreateClusterForm> {
  const c = data?.cluster;
  if (!c) return {};
  const prov = c.provision || c.Provision || {};
  const poolOf = (key: string): DefaultsPool =>
    (c[key] ??
      c[key.charAt(0).toLowerCase() + key.slice(1)] ??
      c[key.toLowerCase()] ??
      {}) as DefaultsPool;
  const vmOf = (pool: DefaultsPool) => pool.vmConfig || pool.VMConfig || {};
  const cpVM = vmOf(poolOf("ControlPlane"));

  const pool = (key: string): Partial<PoolSpec> => {
    const p = poolOf(key);
    if (!p || (p.count === undefined && p.Count === undefined)) return {};
    const vm = vmOf(p);
    const networks: NetworkSpec[] = (vm.networks ?? vm.Networks ?? []).map(
      (n) => ({
        ip: n.ip ?? n.IP ?? "",
        params: { ...(n.networkConfig ?? n.NetworkConfig ?? {}) },
      }),
    );
    return {
      count: p.count ?? p.Count ?? 0,
      cpu: vm.cpu ?? vm.CPU ?? 2,
      ram: vm.ram ?? vm.RAM ?? 2048,
      networks,
      ...gpuSpec(vm.gpu ?? vm.GPU),
    };
  };

  const pc = data?.pluginConn || {};
  const na: DefaultsAutoscaler = c.nodeAutoscaler || c.NodeAutoscaler || {};
  const oc: DefaultsOIDC = c.oidc || c.OIDC || {};
  const wh: DefaultsWebhook = c.webhookAuth || c.WebhookAuth || {};
  return {
    platform: data?.platform || "",
    conn: { ...(pc.conn || pc.Conn || {}) },
    additional: { ...(pc.additional || pc.Additional || {}) },
    forceRecreate: Boolean(data?.force),
    clusterName: c.clusterName || c.ClusterName || "",
    clusterDomain: c.clusterDomain || c.ClusterDomain || "k8s.local",
    template: cpVM.template ?? cpVM.Template ?? "",
    k8sVersion: prov.KubernetesVersion || "v1.35",
    cni: prov.CNI || "flannel",
    cniManifest: prov.CNIManifest || "",
    cri: prov.CRI || prov.cri || "containerd",
    criFields: { ...(prov.criFields ?? prov.CRIFields ?? {}) },
    csi: prov.CSI || prov.csi || "",
    csiFields: { ...(prov.csiFields ?? prov.CSIFields ?? {}) },
    csiValues: prov.CSIValues || prov.csiValues || "",
    gpu: prov.GPU || prov.gpu || "",
    gpuFields: { ...(prov.gpuFields ?? prov.GPUFields ?? {}) },
    gpuValues: prov.GPUValues || prov.gpuValues || "",
    controlVIP: prov.ControlVIP || "",
    podCIDR: prov.PodCIDR || "10.244.0.0/16",
    sshUser: prov.SSHConfig?.SSHUser || "",
    sshPassword: prov.SSHConfig?.SSHPassword || "",
    sshKey: prov.SSHConfig?.SSHKey || "",
    sshPasswordQuartermasterId: prov.SSHConfig?.SSHPasswordQuartermasterID || "",
    sshKeyQuartermasterId: prov.SSHConfig?.SSHKeyQuartermasterID || "",
    controlPlane: { count: 1, cpu: 2, ram: 2048, disks: [], networks: [], ...pool("ControlPlane") },
    worker: { count: 0, cpu: 2, ram: 2048, disks: [], networks: [], ...pool("Worker") },
    lb: { count: 0, cpu: 2, ram: 2048, disks: [], networks: [], ...pool("LB") },
    nodeAutoscaler: normalizeAutoscaler(na),
    oidc: normalizeOIDC(oc),
    webhookAuth: normalizeWebhook(wh),
  };
}

export function emptyForm(): CreateClusterForm {
  return {
    platform: "",
    existingMode: false,
    existingNodes: [],
    template: "",
    conn: {},
    additional: {},
    clusterName: "",
    clusterDomain: "k8s.local",
    k8sVersion: "v1.35",
    forceRecreate: false,
    controlVIP: "",
    podCIDR: "10.244.0.0/16",
    cni: "flannel",
    cniManifest: "",
    cri: "containerd",
    criFields: {},
    csi: "",
    csiFields: {},
    csiValues: "",
    gpu: "",
    gpuFields: {},
    gpuValues: "",
    sshUser: "",
    sshPassword: "",
    sshKey: "",
    sshPasswordQuartermasterId: "",
    sshKeyQuartermasterId: "",
    controlPlane: { count: 1, cpu: 2, ram: 2048, disks: [], networks: [] },
    worker: { count: 0, cpu: 2, ram: 2048, disks: [], networks: [] },
    lb: { count: 0, cpu: 2, ram: 2048, disks: [], networks: [] },
    nodeAutoscaler: { ...DEFAULT_NODE_AUTOSCALER },
    oidc: { ...DEFAULT_CLUSTER_OIDC },
    webhookAuth: { ...DEFAULT_CLUSTER_WEBHOOK },
    installApps: [],
  };
}


/** Kubernetes versions offered by the cluster forms (newest first). */
export const K8S_VERSIONS = ["v1.38", "v1.37", "v1.36", "v1.35", "v1.34", "v1.33", "v1.32", "v1.31"];

/** The version labelled "(Latest)" in the UI. */
export const LATEST_K8S_VERSION = K8S_VERSIONS[0];
