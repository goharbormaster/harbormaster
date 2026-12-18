import { useQuery } from "@tanstack/react-query";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import {
  CLUSTER_STATUS,
  type QuickInspect,
} from "@/lib/cluster";
import { StatusBadge } from "./StatusBadge";

function formatQuickMem(raw: string | undefined): string {
  const str = String(raw || "").trim();
  const match = str.match(/^(\d+(?:\.\d+)?)\s*(Ki|Mi|Gi|Ti|K|M|G|T)?$/i);
  if (!match) return str || "-";
  const val = parseFloat(match[1]);
  const unit = match[2] || "";
  const multipliers: Record<string, number> = {
    "": 1,
    K: 1e3,
    M: 1e6,
    G: 1e9,
    T: 1e12,
    Ki: 1024,
    Mi: 1024 ** 2,
    Gi: 1024 ** 3,
    Ti: 1024 ** 4,
  };
  const bytes = val * (multipliers[unit] ?? 1);
  const gb = bytes / 1e9;
  if (gb >= 1) {
    const rounded = Math.round(gb * 2) / 2;
    return `${Number.isInteger(rounded) ? rounded : rounded.toFixed(1)} GB`;
  }
  return `${Math.round(bytes / 1e6)} MB`;
}

/**
 * Quick-inspect modal: one-shot GET /api/clusters/{ref}/quick with
 * compute/network/platform summary and a node table. Mirrors
 * frontend/js/cluster/quick_inspect_modal.js.
 */
export function QuickInspectModal({
  clusterRef,
  onClose,
}: {
  clusterRef: string | null;
  onClose: () => void;
}) {
  const { t } = useT();
  const { data, isPending, isError } = useQuery<QuickInspect>({
    queryKey: ["quick-inspect", clusterRef],
    queryFn: () => api.get<QuickInspect>(`/api/clusters/${encodeURIComponent(clusterRef ?? "")}/quick`),
    enabled: clusterRef !== null,
    retry: false,
  });

  const title = data?.name
    ? `Quick Inspect: ${data.name}`
    : clusterRef
      ? `Quick Inspect: ${clusterRef}`
      : "";

  return (
    <Dialog
      open={clusterRef !== null}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="flex max-h-[88vh] flex-col sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-3">
            {title}
            {isPending ? (
              <StatusBadge status={CLUSTER_STATUS.UNKNOWN} label="Loading..." />
            ) : data ? (
              <StatusBadge
                status={data.healthy ? CLUSTER_STATUS.READY : data.status}
                label={data.healthy ? t("cluster.healthy") : undefined}
              />
            ) : null}
          </DialogTitle>
        </DialogHeader>

        {renderSummary(data, t)}

        <div className="min-h-0 flex-1 overflow-y-auto">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("common.nodes")}</TableHead>
                <TableHead>{t("common.role")}</TableHead>
                <TableHead>IP</TableHead>
                <TableHead>{t("update.status")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              <QuickNodes data={data} loading={isPending} error={isError} t={t} />
            </TableBody>
          </Table>
        </div>
      </DialogContent>
    </Dialog>
  );
}

function renderSummary(
  data: QuickInspect | undefined,
  t: (key: string, params?: Record<string, string | number>) => string,
) {
  if (!data) return null;
  const k8sVer = data.k8sVersion || data.targetK8sVersion || "";
  // Live capacity (from the apiserver) beats the VM-pool allocation for
  // imported/external clusters, where no pools are defined.
  const live = !!data.metrics?.source;
  const liveCPU = data.metrics?.cpuTotalCores ?? 0;
  const liveMemBytes = data.metrics?.memTotalBytes ?? 0;
  const hasLiveCapacity = live && (liveCPU > 0 || liveMemBytes > 0);
  const cpu = hasLiveCapacity ? Math.round(liveCPU) : (data.totalCPUs ?? 0);
  const ramGb = hasLiveCapacity
    ? (liveMemBytes / 1024 ** 3).toFixed(1)
    : data.totalRAMMB
      ? (data.totalRAMMB / 1024).toFixed(1)
      : "0.0";
  return (
    <div className="grid grid-cols-3 gap-3 text-sm">
      <div>
        <div className="text-xs text-muted-foreground">
          {hasLiveCapacity ? t("common.capacity.live") : t("common.allocated.compute")}
        </div>
        <div>{t("cluster.vcpu.gb.ram.cpu.ram", { cpu, ram: ramGb })}</div>
      </div>
      <div>
        <div className="text-xs text-muted-foreground">{t("common.control.vip.cidr")}</div>
        <div>
          {data.controlVIP} ({data.podCIDR})
        </div>
      </div>
      <div>
        <div className="text-xs text-muted-foreground">{t("common.platform.k8s")}</div>
        <div>{k8sVer ? `${data.platform} · ${k8sVer}` : data.platform}</div>
      </div>
    </div>
  );
}

function QuickNodes({
  data,
  loading,
  error,
  t,
}: {
  data: QuickInspect | undefined;
  loading: boolean;
  error: boolean;
  t: (key: string, params?: Record<string, string | number>) => string;
}) {
  if (loading) {
    return (
      <TableRow>
        <TableCell colSpan={4} className="text-muted-foreground">
          Loading metrics...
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
                <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">{n.internalIP}</span>
              </TableCell>
              <TableCell>
                <StatusBadge status={isReady ? CLUSTER_STATUS.READY : CLUSTER_STATUS.FAILED} label={n.status} />{" "}
                {n.cpuCapacity} CPU / {formatQuickMem(n.memoryCapacity)}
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
              <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">{n.IP}</span>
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
