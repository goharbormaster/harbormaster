/**
 * Cluster config accessors.
 *
 * The API serializes cluster config with Go struct names (PascalCase)
 * from older endpoints and lowercase json tags from newer ones, so the
 * same value can arrive as either casing. These helpers read whichever
 * alias is present and normalize the result into typed shapes, so views
 * never repeat the `x || X` dance or reach for `any`.
 */

import type { ClusterConfig } from "@/lib/cluster";
import {
  normalizeAutoscaler,
  normalizeOIDC,
  normalizeWebhook,
  type ClusterOIDCSpec,
  type ClusterWebhookSpec,
  type NodeAutoscalerSpec,
} from "@/lib/deploy";
import { pick } from "@/lib/utils";

/** Alias lookup that always returns an object. */
function pickObject<T extends object>(obj: unknown, ...keys: string[]): T {
  const value = pick<T>(obj, ...keys);
  return (value && typeof value === "object" ? value : {}) as T;
}

export interface ProvisionSSHConfig {
  SSHUser?: string;
  SSHPassword?: string;
  SSHKey?: string;
  SSHPasswordQuartermasterID?: string;
  SSHKeyQuartermasterID?: string;
  InsecureHostKey?: boolean;
}

/** Provisioning section (networking, k8s version, CRI/CNI/CSI, SSH). */
export interface ProvisionConfig {
  ControlVIP?: string;
  KubernetesVersion?: string;
  PodCIDR?: string;
  NetInterface?: string;
  CNI?: string;
  CNIManifest?: string;
  CRI?: string;
  cri?: string;
  CSI?: string;
  csi?: string;
  CSIValues?: string;
  csiValues?: string;
  GPU?: string;
  gpu?: string;
  GPUValues?: string;
  gpuValues?: string;
  criFields?: Record<string, string>;
  CRIFields?: Record<string, string>;
  csiFields?: Record<string, string>;
  CSIFields?: Record<string, string>;
  gpuFields?: Record<string, string>;
  GPUFields?: Record<string, string>;
  SSHConfig?: ProvisionSSHConfig;
}

export function clusterProvision(config?: ClusterConfig): ProvisionConfig {
  return pickObject<ProvisionConfig>(config, "provision", "Provision");
}

export interface VMView {
  cpu?: number;
  CPU?: number;
  ram?: number;
  RAM?: number;
  template?: string;
  Template?: string;
  disks?: unknown[];
  Disks?: unknown[];
  networks?: unknown[];
  Networks?: unknown[];
}

export interface PoolView {
  count?: number;
  Count?: number;
  vmConfig?: VMView;
  VMConfig?: VMView;
}

export type PoolSelector = "controlPlane" | "worker" | "lb";

const POOL_ALIASES: Record<PoolSelector, [string, string]> = {
  controlPlane: ["controlPlane", "ControlPlane"],
  worker: ["worker", "Worker"],
  lb: ["lb", "LB"],
};

export function clusterPool(config: ClusterConfig | undefined, which: PoolSelector): PoolView {
  return pickObject<PoolView>(config, ...POOL_ALIASES[which]);
}

/** Pool selector for a node role ("control-plane" | "worker" | "lb"). */
export function poolForRole(role: string): PoolSelector {
  if (role === "worker") return "worker";
  if (role === "control-plane") return "controlPlane";
  return "lb";
}

export function poolVM(pool: unknown): VMView {
  return pickObject<VMView>(pool, "vmConfig", "VMConfig");
}

export function poolTemplate(pool: unknown): string {
  // Mirrors the original `p?.vmConfig?.template ?? p?.VMConfig?.Template`.
  const vmConfig = pick<VMView>(pool, "vmConfig");
  const VMConfig = pick<VMView>(pool, "VMConfig");
  return vmConfig?.template ?? VMConfig?.Template ?? "";
}

/** Non-empty pool templates in control-plane, worker, lb order. */
export function poolTemplates(config?: ClusterConfig): string[] {
  return (["controlPlane", "worker", "lb"] as PoolSelector[])
    .map((which) => poolTemplate(clusterPool(config, which)))
    .filter(Boolean);
}

/** The first pool template (they usually share one). */
export function clusterTemplate(config?: ClusterConfig): string {
  return poolTemplates(config)[0] ?? "";
}

/** True when the pools disagree on their VM template. */
export function clusterTemplateMixed(config?: ClusterConfig): boolean {
  return new Set(poolTemplates(config)).size > 1;
}

export function clusterAutoscaler(config?: ClusterConfig): NodeAutoscalerSpec {
  return normalizeAutoscaler(pick(config, "nodeAutoscaler", "NodeAutoscaler"));
}

export function clusterOIDCSpec(config?: ClusterConfig): ClusterOIDCSpec {
  return normalizeOIDC(pick(config, "oidc", "OIDC"));
}

export function clusterWebhookSpec(config?: ClusterConfig): ClusterWebhookSpec {
  return normalizeWebhook(pick(config, "webhookAuth", "WebhookAuth"));
}

/** Whether apiserver webhook auth is turned on for this cluster. */
export function webhookAuthEnabled(config?: ClusterConfig): boolean {
  return clusterWebhookSpec(config).enabled;
}

export interface PluginConnSections {
  conn: Record<string, string>;
  additional: Record<string, string>;
}

/** Drydock connection sections, normalizing {conn, Conn} / {additional, Additional}. */
export function pluginConnSections(pluginConn: Record<string, unknown> | undefined): PluginConnSections {
  return {
    conn: { ...(pick<Record<string, string>>(pluginConn, "conn", "Conn") ?? {}) },
    additional: { ...(pick<Record<string, string>>(pluginConn, "additional", "Additional") ?? {}) },
  };
}
