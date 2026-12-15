import { useT } from "@/i18n";
import { usePermission, PERMS } from "@/lib/perms";
import type { ClusterRecord } from "@/lib/cluster";
import { ScopedBarrelmenSection } from "@/features/barrelmen/ScopedBarrelmenSection";

/**
 * Cluster Barrelmen tab: this cluster's own barrelman scope
 * (alerting plugins for this cluster only). Scopes are unique —
 * domain/global settings are neither inherited nor rewritten here.
 * Managed via the scoped endpoints, gated by
 * barrelmen:cluster:read/write (the global barrelmen permissions
 * imply them).
 */
export function ClusterBarrelmenTab({
  refLabel,
  cluster,
}: {
  refLabel: string;
  cluster?: ClusterRecord;
}) {
  const { t } = useT();
  const canWrite = usePermission(PERMS.barrelmenClusterWrite);
  const ref = cluster?.id || refLabel;

  return (
    <section className="rounded-lg border p-4">
      <h3 className="mb-1 text-sm font-semibold">{t("barrelmen.clusterScopeTitle")}</h3>
      <p className="mb-3 text-xs text-muted-foreground">{t("barrelmen.clusterScopeHint")}</p>
      <ScopedBarrelmenSection
        key={`cluster:${ref}`}
        getPath={`/api/clusters/${encodeURIComponent(ref)}/barrelmen`}
        putPath={`/api/clusters/${encodeURIComponent(ref)}/barrelmen`}
        testPathBase={`/api/clusters/${encodeURIComponent(ref)}/barrelmen`}
        canWrite={canWrite}
      />
    </section>
  );
}
