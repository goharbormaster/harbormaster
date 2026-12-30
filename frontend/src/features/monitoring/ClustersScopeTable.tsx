import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { StatusBadge } from "@/components/StatusBadge";
import { ClusterBadge } from "@/components/ClusterBadge";
import { DomainBadge } from "@/components/DomainBadge";
import { useT } from "@/i18n";
import { statusLabelKey } from "@/lib/cluster";
import { fmtGB, nodeBreakdownText, type MonitoringCluster } from "@/lib/monitoring";
import { openCluster, openDomain } from "@/lib/navigation";

/**
 * Clusters-in-scope table of the Monitoring view: cluster and domain
 * badges link to their pages, status and capacity columns are read-only.
 */
export function ClustersScopeTable({ clusters }: { clusters: MonitoringCluster[] }) {
  const { t } = useT();
  if (clusters.length === 0) {
    return <p className="text-sm text-muted-foreground">—</p>;
  }
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>{t("monitoring.col.cluster")}</TableHead>
          <TableHead>{t("monitoring.col.domain")}</TableHead>
          <TableHead>{t("monitoring.col.platform")}</TableHead>
          <TableHead>{t("monitoring.col.status")}</TableHead>
          <TableHead>{t("monitoring.col.nodes")}</TableHead>
          <TableHead>{t("monitoring.col.cpu")}</TableHead>
          <TableHead>{t("monitoring.col.memory")}</TableHead>
          <TableHead>{t("monitoring.col.gpu")}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {clusters.map((c) => (
          <TableRow key={c.id} className="transition-colors hover:bg-muted/40">
            <TableCell>
              <ClusterBadge cluster={c.name} onClick={() => openCluster(c.id)} title={c.id} />
            </TableCell>
            <TableCell>
              {c.domain ? (
                <DomainBadge domain={c.domain} onClick={() => openDomain()} />
              ) : (
                "—"
              )}
            </TableCell>
            <TableCell>
              {c.platform ? (
                <span className="rounded-full border border-border/70 bg-muted/40 px-1.5 py-px text-xs text-muted-foreground">
                  {c.platform}
                </span>
              ) : (
                <span className="text-muted-foreground">—</span>
              )}
            </TableCell>
            <TableCell>
              <StatusBadge status={c.status} label={t(statusLabelKey(c.status) ?? c.status)} />
            </TableCell>
            <TableCell>
              <div className="flex items-center gap-2">
                <span className="tabular-nums">{c.nodes}</span>
                {nodeBreakdownText(c) ? (
                  <span className="text-xs text-muted-foreground">({nodeBreakdownText(c)})</span>
                ) : null}
              </div>
            </TableCell>
            <TableCell className="tabular-nums">
              {c.liveCpu || c.cpu ? (
                <>
                  {c.liveCpu || c.cpu} <span className="text-xs text-muted-foreground">vCPU</span>
                </>
              ) : (
                <span className="text-xs text-muted-foreground">n/a</span>
              )}
            </TableCell>
            <TableCell>
              {c.liveMemoryMB || c.memoryMB ? (
                <span className="tabular-nums">{fmtGB(c.liveMemoryMB || c.memoryMB)}</span>
              ) : (
                <span className="text-xs text-muted-foreground">n/a</span>
              )}
            </TableCell>
            <TableCell className="tabular-nums">
              {c.liveGpu || c.gpu ? (
                <>
                  {c.liveGpu || c.gpu} <span className="text-xs text-muted-foreground">GPU</span>
                </>
              ) : (
                <span className="text-xs text-muted-foreground">n/a</span>
              )}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}
