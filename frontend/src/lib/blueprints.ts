import type { DefaultsResponse } from "@/lib/deploy";

/** One catalog app saved in a blueprint (mirrors model.AppBlueprint). */
export interface AppBlueprint {
  appId: string;
  fields?: Record<string, string>;
  valuesYaml?: string;
}

/** A saved, reusable cluster spec (mirrors model.ClusterBlueprint). */
export interface ClusterBlueprint {
  id: string;
  name: string;
  description?: string;
  platform?: string;
  pluginConn?: Record<string, unknown>;
  cluster: Record<string, unknown>;
  apps?: AppBlueprint[];
  builtIn?: boolean;
  createdAt?: string;
  updatedAt?: string;
}

/** The editable part of a blueprint (what the YAML editor round-trips). */
export type BlueprintSpec = Pick<ClusterBlueprint, "platform" | "pluginConn" | "cluster" | "apps">;

export function blueprintSpec(bp: ClusterBlueprint): BlueprintSpec {
  return { platform: bp.platform, pluginConn: bp.pluginConn, cluster: bp.cluster, apps: bp.apps };
}

/**
 * Shape a blueprint like /api/defaults so the create-cluster form can
 * prefill from it with formFromDefaults.
 */
export function blueprintAsDefaults(bp: ClusterBlueprint): DefaultsResponse {
  return {
    platform: bp.platform,
    pluginConn: (bp.pluginConn ?? {}) as DefaultsResponse["pluginConn"],
    cluster: bp.cluster as DefaultsResponse["cluster"],
  };
}
