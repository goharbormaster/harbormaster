import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Table,
  TableBody,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useT } from "@/i18n";
import { CLUSTER_STATUS } from "@/lib/cluster";
import { StatusBadge } from "@/components/StatusBadge";
import { QuickInspectNodes } from "./QuickInspectNodes";
import { QuickInspectSummary } from "./QuickInspectSummary";
import { useQuickInspect } from "./useQuickInspect";

/**
 * Quick-inspect modal: one-shot GET /api/clusters/{ref}/quick with a
 * compute/network/platform summary and a node table. Data fetching lives in
 * useQuickInspect, the summary and node rows are presentational components.
 */
export function QuickInspectModal({
  clusterRef,
  onClose,
}: {
  clusterRef: string | null;
  onClose: () => void;
}) {
  const { t } = useT();
  const { data, isPending, isError } = useQuickInspect(clusterRef);

  const title = data?.name
    ? `Quick Inspect: ${data.name}`
    : clusterRef
      ? `Quick Inspect: ${clusterRef}`
      : "";

  return (
    <Dialog
      open={clusterRef !== null}
      onOpenChange={(open) => {
        if (!open) onClose();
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

        <QuickInspectSummary data={data} />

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
              <QuickInspectNodes data={data} loading={isPending} error={isError} />
            </TableBody>
          </Table>
        </div>
      </DialogContent>
    </Dialog>
  );
}
