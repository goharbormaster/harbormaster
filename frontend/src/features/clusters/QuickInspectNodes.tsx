import {
  TableCell,
  TableRow,
} from "@/components/ui/table";
import { useT } from "@/i18n";
import { CLUSTER_STATUS, type QuickInspect } from "@/lib/cluster";
import { formatK8sMemory } from "@/lib/inspect";
import { StatusBadge } from "@/components/StatusBadge";

const IP_PILL = "tabular-nums";

/**
 * Node rows of the quick-inspect table: live apiserver stats when the
 * cluster is reachable, else the provisioned node inventory, else a
 * registered/undeployed note.
 */
export function QuickInspectNodes({
  data,
  loading,
  error,
}: {
  data: QuickInspect | undefined;
  loading: boolean;
  error: boolean;
}) {
  const { t } = useT();

  if (loading) {
    return (
      <TableRow>
        <TableCell colSpan={4} className="text-muted-foreground">
          {t("common.loading")}
        </TableCell>
      </TableRow>
    );
  }
  if (error || !data) {
    return (
      <TableRow>
        <TableCell colSpan={4} className="text-muted-foreground">
          —
        </TableCell>
      </TableRow>
    );
  }

  if (data.liveNodeStats?.length) {
    return (
      <>
        {data.liveNodeStats.map((n) => {
          const isReady = String(n.status).startsWith("Ready");
          return (
            <TableRow key={n.name}>
              <TableCell>
                <strong>{n.name}</strong>
              </TableCell>
              <TableCell>{n.roles}</TableCell>
              <TableCell>
                <span className={IP_PILL}>{n.internalIP}</span>
              </TableCell>
              <TableCell>
                <StatusBadge
                  status={isReady ? CLUSTER_STATUS.READY : CLUSTER_STATUS.FAILED}
                  label={n.status}
                />{" "}
                <span className="text-xs text-muted-foreground">
                  {n.cpuCapacity} CPU / {formatK8sMemory(n.memoryCapacity)}
                  {(n.gpuAllocatable ?? 0) > 0
                    ? ` / ${n.gpuAllocated ?? 0} of ${n.gpuAllocatable} GPU`
                    : ""}
                </span>
              </TableCell>
            </TableRow>
          );
        })}
      </>
    );
  }

  if (data.nodes?.length) {
    const isFailed = data.status === CLUSTER_STATUS.FAILED;
    const nodeLabel = isFailed ? "Unreachable" : "Provisioned";
    return (
      <>
        {data.nodes.map((n) => (
          <TableRow key={n.Name}>
            <TableCell>
              <strong>{n.Name}</strong>
            </TableCell>
            <TableCell>{n.Role}</TableCell>
            <TableCell>
              <span className={IP_PILL}>{n.IP}</span>
            </TableCell>
            <TableCell>
              <StatusBadge
                status={isFailed ? CLUSTER_STATUS.FAILED : data.status}
                label={nodeLabel}
              />
            </TableCell>
          </TableRow>
        ))}
      </>
    );
  }

  return (
    <TableRow>
      <TableCell colSpan={4} className="text-muted-foreground">
        Cluster is registered ({data.status || CLUSTER_STATUS.UNKNOWN}), VMs not deployed yet.
      </TableCell>
    </TableRow>
  );
}
