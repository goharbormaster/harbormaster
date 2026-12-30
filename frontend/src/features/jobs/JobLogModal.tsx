import { useQuery } from "@tanstack/react-query";
import { Copy, X } from "lucide-react";
import { toast } from "sonner";
import { LogLines } from "@/components/LogLines";
import { DialogFooter } from "@/components/ui/dialog";
import { RESULT_LABEL } from "./constants";
import type { JobRecord } from "./types";
import { formatDuration, formatStarted } from "./format";
import { api } from "@/lib/api";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { useT } from "@/i18n";

export function JobLogModal({ jobId, onClose }: { jobId: string | null; onClose: () => void }) {
  const { t } = useT();
  const jobQuery = useQuery<JobRecord>({
    queryKey: ["job", jobId],
    queryFn: () => api.get<JobRecord>(`/api/jobs/${encodeURIComponent(jobId ?? "")}`),
    enabled: jobId !== null,
    refetchInterval: (query) =>
      query.state.data?.state === "running" ? 2500 : false,
  });
  const rec = jobQuery.data;
  const logText = (rec?.logs || []).join("\n");

  const meta: [string, string][] = rec
    ? [
        [t("jobs.cluster"), rec.cluster || "—"],
        [
          t("jobs.user"),
          `${rec.user || "—"}${rec.provider ? ` (${rec.provider})` : ""}`,
        ],
        [
          t("jobs.action"),
          rec.appName || rec.appId
            ? `${rec.action || ""} · ${rec.appName || rec.appId}`
            : rec.action || "—",
        ],
        [t("jobs.result"), t(RESULT_LABEL[rec.state || ""] || rec.state || "")],
        [t("jobs.started"), formatStarted(rec.startedAt, t)],
        ...(rec.finishedAt
          ? [[t("jobs.finished"), formatStarted(rec.finishedAt, t)] as [string, string]]
          : []),
        ...(formatDuration(rec)
          ? [[t("jobs.duration"), formatDuration(rec)] as [string, string]]
          : []),
        ...(rec.error ? [[t("jobs.error"), rec.error] as [string, string]] : []),
      ]
    : [];

  const copyLogs = async () => {
    try {
      await navigator.clipboard.writeText(logText);
    } catch {
      /* clipboard unavailable; legacy still toasts */
    }
    toast.success(t("jobs.copied"));
  };

  return (
    <Dialog
      open={jobId !== null}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-w-3xl sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>{t("jobs.job.log")}</DialogTitle>
        </DialogHeader>
        {meta.length ? (
          <dl className="grid grid-cols-[110px_1fr] gap-x-3 gap-y-1 text-sm">
            {meta.map(([label, value]) => (
              <div key={label} className="contents">
                <dt className="text-muted-foreground">{label}:</dt>
                <dd className="break-words">{value}</dd>
              </div>
            ))}
          </dl>
        ) : null}
        <LogLines
          text={jobQuery.isPending ? "" : logText}
          className="max-h-[55vh]"
          emptyText={jobQuery.isPending ? "…" : t("jobs.no.logs.recorded")}
        />
        <DialogFooter>
          <Button variant="outline" onClick={() => void copyLogs()}><Copy />
            {t("jobs.copy.logs")}
          </Button>
          <Button onClick={onClose}><X />{t("jobs.close")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

