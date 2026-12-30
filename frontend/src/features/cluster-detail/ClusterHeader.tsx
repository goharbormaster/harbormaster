import { ChevronRight } from "lucide-react";
import type { ReactNode } from "react";
import { ResolvedStatusBadge } from "@/components/StatusBadge";
import { useT } from "@/i18n";
import { clusterProvision } from "@/lib/clusterConfig";
import type { ClusterRecord } from "@/lib/cluster";

function ConfigTile({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="rounded-lg border bg-card px-3 py-2">
      <div className="text-[11px] tracking-wide text-muted-foreground uppercase">{label}</div>
      <div className="truncate font-mono text-sm">{children}</div>
    </div>
  );
}

/**
 * Cluster page header: breadcrumb, title with ID/version/status, the
 * lifecycle-actions slot and the config/runtime strips. Purely
 * presentational - the page owns the queries and mutations.
 */
export function ClusterHeader({
  cluster,
  badgeLabel,
  badgeStatus,
  serverVersion,
  isExternal,
  criValue,
  cniValue,
  csiValue,
  gpuValue,
  children,
}: {
  cluster: ClusterRecord;
  badgeLabel: string;
  badgeStatus: string;
  serverVersion?: string;
  isExternal: boolean;
  criValue: string;
  cniValue: string;
  csiValue: string;
  gpuValue: string;
  /** Lifecycle action buttons rendered between the title and the strips. */
  children?: ReactNode;
}) {
  const { t } = useT();
  const prov = clusterProvision(cluster.config);
  return (
    <>
      <div className="mb-1 flex items-center gap-1 text-sm text-muted-foreground">
        <a href="/?view=cluster" className="hover:text-foreground">
          {t("ui.cluster.list")}
        </a>
        <ChevronRight className="h-3.5 w-3.5" />
        <span className="text-foreground">{cluster.name}</span>
      </div>
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">{`Cluster: ${cluster.name}`}</h1>
        {cluster.id ? (
          <span className="font-mono text-xs text-muted-foreground" title={cluster.id}>
            ID {cluster.id.slice(0, 8)}
          </span>
        ) : null}
        {serverVersion ? (
          <span className="rounded-full bg-muted px-2 py-0.5 text-xs font-medium">{serverVersion}</span>
        ) : null}
        <ResolvedStatusBadge label={badgeLabel} badgeStatus={badgeStatus} />
      </div>

      {children}

      <div className="mb-4 grid grid-cols-1 gap-3 sm:grid-cols-3">
        <ConfigTile label={t("common.control.vip")}>
          {isExternal ? "External API" : prov.ControlVIP || "—"}
        </ConfigTile>
        <ConfigTile label={t("cluster.kubernetes.version")}>
          {serverVersion || prov.KubernetesVersion || "—"}
        </ConfigTile>
        <ConfigTile label={t("cluster.platform.pod.cidr")}>
          {isExternal
            ? "external • imported kubeconfig"
            : `${cluster.platform} • ${prov.PodCIDR || "10.244.0.0/16"}`}
        </ConfigTile>
      </div>

      <div className="mb-4 grid grid-cols-1 gap-3 sm:grid-cols-3">
        <ConfigTile label={t("common.cri.container.runtime")}>{criValue}</ConfigTile>
        <ConfigTile label={t("common.cni.network.plugin")}>{cniValue}</ConfigTile>
        <ConfigTile label={t("common.csi.storage.driver")}>{csiValue}</ConfigTile>
        <ConfigTile label={t("common.gpu.device.plugin")}>{gpuValue}</ConfigTile>
      </div>
    </>
  );
}
