/**
 * Cluster Settings form model: the editable shape, its defaults, and
 * seeding from a stored cluster record (legacy populateSettingsForm).
 * Kept separate from the view so the tab stays focused on rendering.
 */

import type { ClusterRecord } from "@/lib/cluster";
import {
  DEFAULT_CLUSTER_OIDC,
  DEFAULT_CLUSTER_WEBHOOK,
  DEFAULT_NODE_AUTOSCALER,
  type ClusterOIDCSpec,
  type ClusterWebhookSpec,
  type NodeAutoscalerSpec,
} from "@/lib/deploy";
import {
  clusterAutoscaler,
  clusterOIDCSpec,
  clusterProvision,
  clusterTemplate,
  clusterTemplateMixed,
  clusterWebhookSpec,
  pluginConnSections,
} from "@/lib/clusterConfig";
import { pickTruthy } from "@/lib/utils";

export interface SettingsForm {
  k8sVersion: string;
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
  controlVIP: string;
  podCIDR: string;
  netInterface: string;
  sshUser: string;
  sshPassword: string;
  sshKey: string;
  sshPasswordQuartermasterId: string;
  sshKeyQuartermasterId: string;
  insecureHostKey: boolean;
  nodeAutoscaler: NodeAutoscalerSpec;
  oidc: ClusterOIDCSpec;
  webhookAuth: ClusterWebhookSpec;
  template: string;
  templateMixed: boolean;
  pluginConn: { conn: Record<string, string>; additional: Record<string, string> };
  applyNow: boolean;
}

export function emptySettingsForm(): SettingsForm {
  return {
    k8sVersion: "v1.35",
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
    controlVIP: "",
    podCIDR: "",
    netInterface: "ens33",
    sshUser: "",
    sshPassword: "",
    sshKey: "",
    sshPasswordQuartermasterId: "",
    sshKeyQuartermasterId: "",
    insecureHostKey: false,
    nodeAutoscaler: { ...DEFAULT_NODE_AUTOSCALER },
    oidc: { ...DEFAULT_CLUSTER_OIDC },
    webhookAuth: { ...DEFAULT_CLUSTER_WEBHOOK },
    template: "",
    templateMixed: false,
    pluginConn: { conn: {}, additional: {} },
    applyNow: false,
  };
}

/**
 * Seed the form from the stored cluster config, reading both the
 * PascalCase and lowercase wire casings. Fields not present in the
 * cluster keep their previous value.
 */
export function settingsFormFromCluster(prev: SettingsForm, cluster: ClusterRecord): SettingsForm {
  const prov = clusterProvision(cluster.config);
  return {
    ...prev,
    k8sVersion: prov.KubernetesVersion || "v1.35",
    cni: prov.CNI || "flannel",
    cniManifest: prov.CNIManifest || "",
    cri: pickTruthy<string>(prov, "CRI", "cri") || "containerd",
    criFields: { ...(prov.criFields ?? prov.CRIFields ?? {}) },
    csi: pickTruthy<string>(prov, "CSI", "csi") || "",
    csiFields: { ...(prov.csiFields ?? prov.CSIFields ?? {}) },
    csiValues: pickTruthy<string>(prov, "CSIValues", "csiValues") || "",
    gpu: pickTruthy<string>(prov, "GPU", "gpu") || "",
    gpuFields: { ...(prov.gpuFields ?? prov.GPUFields ?? {}) },
    gpuValues: pickTruthy<string>(prov, "GPUValues", "gpuValues") || "",
    controlVIP: prov.ControlVIP || "",
    podCIDR: prov.PodCIDR || "",
    netInterface: prov.NetInterface || "ens33",
    sshUser: prov.SSHConfig?.SSHUser || "",
    // Secrets never round-trip: blank means "keep the server value".
    sshPassword: "",
    sshKey: "",
    sshPasswordQuartermasterId: prov.SSHConfig?.SSHPasswordQuartermasterID || "",
    sshKeyQuartermasterId: prov.SSHConfig?.SSHKeyQuartermasterID || "",
    insecureHostKey: prov.SSHConfig?.InsecureHostKey ?? false,
    nodeAutoscaler: clusterAutoscaler(cluster.config),
    oidc: clusterOIDCSpec(cluster.config),
    webhookAuth: clusterWebhookSpec(cluster.config),
    template: clusterTemplate(cluster.config),
    templateMixed: clusterTemplateMixed(cluster.config),
    pluginConn: pluginConnSections(cluster.pluginConn),
  };
}
