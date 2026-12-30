import { useEffect } from "react";
import { useQuery } from "@tanstack/react-query";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { clusterProvision } from "@/lib/clusterConfig";
import { INSPECTABLE_STATUSES, type InspectData } from "@/lib/inspect";
import type { CatalogApp } from "@/lib/apps";
import { installedAppIdsByType, type ManifestObject } from "@/lib/apps";
import type { InstalledRelease } from "@/lib/structure";
import {
  normalizeStatus,
  resolveClusterBadge,
  type ClusterJobStatus,
  type ClusterPower,
  type ClusterRecord,
} from "@/lib/cluster";

/**
 * Data layer of the cluster page: the cluster record, job status, power
 * state, inspector snapshot and catalog, plus everything derived from
 * them (status badge, running flags, CRI/CNI/CSI display labels).
 * The page keeps only UI state (tabs, dialogs, logs sink) on top.
 */
export function useClusterDetailData(ref: string, refreshMs: string) {
  const { t } = useT();
  const clustersQuery = useQuery<ClusterRecord[]>({
    queryKey: ["clusters"],
    queryFn: () => api.get<ClusterRecord[]>("/api/clusters"),
    refetchInterval: 2000,
  });
  const cluster = (clustersQuery.data ?? []).find((c) => c.id === ref || c.name === ref);
  const isExternal = cluster?.platform === "external";
  const isExisting = cluster?.platform === "existing";

  const statusQuery = useQuery<ClusterJobStatus>({
    queryKey: ["cluster-status", ref],
    queryFn: () => api.get<ClusterJobStatus>(`/api/status?cluster=${encodeURIComponent(ref)}`),
    refetchInterval: 2000,
    enabled: !!cluster,
  });
  const jobStatus = statusQuery.data;

  const powerQuery = useQuery<ClusterPower>({
    queryKey: ["cluster-power", ref],
    queryFn: () => api.get<ClusterPower>(`/api/clusters/${encodeURIComponent(ref)}/power`),
    refetchInterval: 5000,
    enabled: !!cluster && !isExternal && !isExisting,
  });
  const power = powerQuery.data;

  // Inspector data (overview/nodes tabs): fetched while the cluster is
  // inspectable; cadence follows the auto-refresh combobox.
  const inspectable = INSPECTABLE_STATUSES.has(
    normalizeStatus(cluster?.effectiveStatus || cluster?.status),
  );
  const refreshMsNum = Number(refreshMs) || 0;
  const inspectQuery = useQuery<InspectData>({
    queryKey: ["inspect", ref],
    queryFn: () => api.get<InspectData>(`/api/clusters/${encodeURIComponent(ref)}/inspect`),
    enabled: !!cluster && inspectable,
    refetchInterval: refreshMsNum > 0 ? refreshMsNum : false,
    retry: false,
  });

  // Catalog apps (cached ["apps"] query) resolve the CRI/CNI app IDs
  // stored on the provision config to their display names.
  const appsQuery = useQuery<CatalogApp[]>({
    queryKey: ["apps"],
    queryFn: () => api.get<CatalogApp[]>("/api/apps"),
  });

  // Installed apps: CSI drivers and GPU device plugins can be installed
  // after creation, so the header tiles also read the live releases and
  // manifest groups (same cache keys as the Apps tab).
  const releasesQuery = useQuery<InstalledRelease[]>({
    queryKey: ["cluster-apps", ref],
    queryFn: () => api.get<InstalledRelease[]>(`/api/clusters/${encodeURIComponent(ref)}/apps`),
    enabled: !!cluster && inspectable,
    refetchInterval: 5000,
  });
  const manifestsQuery = useQuery<ManifestObject[]>({
    queryKey: ["cluster-manifest-apps", ref],
    queryFn: () => api.get<ManifestObject[]>(`/api/clusters/${encodeURIComponent(ref)}/apps/manifests`),
    enabled: !!cluster && inspectable,
    refetchInterval: 5000,
  });

  const running = !isExternal && jobStatus?.state === "running";
  // App-install jobs own the persistent app-log sink; any other running job
  // (deploy/destroy/...) must show its own live logs.
  const jobIsAppJob =
    !!jobStatus?.appId || jobStatus?.action === "install" || jobStatus?.action === "update";
  const isReady = cluster?.status === "ready";
  const displayStatus = cluster?.effectiveStatus || cluster?.status;
  const { label: badgeLabel, badgeStatus } = resolveClusterBadge(
    displayStatus,
    jobStatus,
    running,
  );

  const clusterName = cluster?.name;
  useEffect(() => {
    if (clusterName) document.title = `${clusterName} - HarborMaster`;
  }, [clusterName]);

  // API emits lowercase "provision" (model json tag); the accessor reads
  // both casings.
  const prov = clusterProvision(cluster?.config);
  const appNameById = (id: string) => (appsQuery.data ?? []).find((a) => a.id === id)?.name;
  const criId: string = prov.CRI || "containerd";
  const criValue = isExternal ? "—" : appNameById(criId) || criId;
  const cniId: string = prov.CNI || "flannel";
  const cniValue = isExternal
    ? "—"
    : cniId === "custom"
      ? t("common.custom.manifest.url.yaml")
      : appNameById(cniId) || cniId;
  const csiId: string = prov.CSI || "";
  const gpuId: string = prov.GPU || "";
  const installedIds = (type: string) =>
    installedAppIdsByType(
      releasesQuery.data ?? [],
      (manifestsQuery.data ?? []).map((m) => m.appId),
      appsQuery.data ?? [],
      type,
    );
  const installedCsiIds = installedIds("csi");
  const installedGpuIds = installedIds("gpu");
  // One tile per type; CSI lists every installed driver.
  const runtimeNames = (selectedID: string, ids: string[], none: string) => {
    if (isExternal) return "-";
    const names: string[] = [];
    if (selectedID) names.push(appNameById(selectedID) || selectedID);
    for (const id of ids) {
      const n = appNameById(id) || id;
      if (!names.includes(n)) names.push(n);
    }
    return names.length ? names.join(", ") : none;
  };
  const csiValue = runtimeNames(csiId, installedCsiIds, t("common.csi.none"));
  const gpuValue = runtimeNames(gpuId, installedGpuIds, t("common.gpu.none"));

  return {
    cluster,
    clustersQuery,
    isExternal,
    isExisting,
    statusQuery,
    jobStatus,
    powerQuery,
    power,
    inspectable,
    refreshMsNum,
    inspectQuery,
    appsQuery,
    running,
    jobIsAppJob,
    isReady,
    displayStatus,
    badgeLabel,
    badgeStatus,
    prov,
    criValue,
    cniValue,
    csiValue,
    gpuValue,
    installedCsiIds,
    installedGpuIds,
  };
}
