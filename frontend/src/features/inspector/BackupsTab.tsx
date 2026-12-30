import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Archive, TriangleAlert } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { EmptyState } from "@/components/EmptyState";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { errText } from "@/lib/errors";
import { usePermission, PERMS } from "@/lib/perms";
import { cn } from "@/lib/utils";

interface VeleroBackup {
  name: string;
  namespace?: string;
  phase?: string;
  storageLocation?: string;
  totalItems?: number;
  itemsBackedUp?: number;
  errors?: number;
  warnings?: number;
  failureReason?: string;
  startTimestamp?: string;
  completionTimestamp?: string;
  expiration?: string;
}

interface VeleroLocation {
  name: string;
  namespace?: string;
  provider?: string;
  phase?: string;
  message?: string;
}

interface BackupsResponse {
  installed: boolean;
  locations: VeleroLocation[];
  backups: VeleroBackup[];
}

// Shape of GET /api/status?cluster= (cluster job snapshot).
interface JobStatus {
  state?: string;
  action?: string;
  stage?: string;
  error?: string;
}

const PHASE_STYLE: Record<string, string> = {
  Completed: "var(--success)",
  Failed: "var(--danger)",
  PartiallyFailed: "var(--danger)",
  Invalid: "var(--danger)",
  InProgress: "var(--primary)",
  Deleting: "var(--warn)",
};

function PhaseBadge({ phase }: { phase?: string }) {
  const label = phase || "New";
  const color = PHASE_STYLE[label] || "var(--muted-foreground)";
  return (
    <span
      className={cn(
        "inline-flex w-fit items-center gap-1.5 rounded-full border px-2 py-0.5 text-[11px] font-semibold",
      )}
      style={{
        borderColor: `color-mix(in oklch, ${color} 45%, transparent)`,
        color,
      }}
    >
      <span className="size-1.5 rounded-full" style={{ background: color }} />
      {label}
    </span>
  );
}

const when = (ts?: string) =>
  ts && new Date(ts).getFullYear() > 1 ? new Date(ts).toLocaleString() : "—";

// Velero stores expiration as a Go duration ("720h0m0s"); show the hour part.
function ttl(exp?: string): string {
  const hours = exp?.match(/^(\d+)h/)?.[1];
  return hours ? `${hours}h` : (exp ?? "—");
}

/**
 * Backups tab (phase 1, read-only): Velero backup storage health and
 * the velero.io Backup list. Scheduling and restore land later.
 */
export function BackupsTab({
  refLabel,
  onOpenApps,
}: {
  refLabel: string;
  /** Opens the Apps tab so the operator can install Velero. */
  onOpenApps?: () => void;
}) {
  const { t } = useT();
  const canWrite = usePermission(PERMS.resourcesWrite);
  const queryClient = useQueryClient();
  const [polling, setPolling] = useState(false);
  const query = useQuery({
    queryKey: ["backups", refLabel],
    queryFn: () =>
      api.get<BackupsResponse>(`/api/clusters/${encodeURIComponent(refLabel)}/backups`),
  });
  const data = query.data;

  // While a backup job runs, follow the cluster job snapshot and refresh
  // the list once it reaches a terminal state.
  const job = useQuery({
    queryKey: ["backup-job", refLabel],
    queryFn: () => api.get<JobStatus>(`/api/status?cluster=${encodeURIComponent(refLabel)}`),
    enabled: polling,
    refetchInterval: 2000,
  });
  useEffect(() => {
    const state = job.data?.state;
    if (!polling || !state || state === "running") return;
    setPolling(false);
    void queryClient.invalidateQueries({ queryKey: ["backups", refLabel] });
    if (state === "completed") toast.success(t("backups.completed"));
    else toast.error(t("backups.failed", { message: job.data?.error || job.data?.stage || "" }));
  }, [polling, job.data, queryClient, refLabel, t]);

  const backupNow = useMutation({
    mutationFn: () =>
      api.post<{ jobId?: string }>(`/api/clusters/${encodeURIComponent(refLabel)}/backups`, {}),
    onSuccess: () => {
      toast.success(t("backups.job.started"));
      setPolling(true);
    },
    onError: (err) => toast.error(errText(err, t("backups.failed.to.start"))),
  });

  if (data && !data.installed) {
    return (
      <EmptyState
        icon={Archive}
        actions={
          onOpenApps ? (
            <Button variant="outline" onClick={onOpenApps}>
              {t("backups.open.apps")}
            </Button>
          ) : undefined
        }
      >
        {t("backups.not.installed")}
      </EmptyState>
    );
  }

  const badLocation = data?.locations.some((l) => l.phase && l.phase !== "Available");

  return (
    <div>
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-base font-semibold">{t("backups.title")}</h3>
        <div className="flex items-center gap-2">
          <p className="text-xs text-muted-foreground">{t("backups.read.only")}</p>
          {canWrite ? (
            <Button
              disabled={polling || backupNow.isPending}
              onClick={() => backupNow.mutate()}
            >
              <Archive className="mr-1 h-4 w-4" />
              {t("backups.now")}
            </Button>
          ) : null}
        </div>
      </div>
      {polling && job.data?.stage ? (
        <p className="mb-2 text-sm text-muted-foreground">{job.data.stage}</p>
      ) : null}

      {badLocation ? (
        <p className="mb-2 flex items-start gap-1.5 text-sm" style={{ color: "var(--warn)" }}>
          <TriangleAlert className="mt-0.5 size-4 shrink-0" />
          <span>
            {t("backups.storage.location")}: {t("backups.unavailable")}
            {data!.locations
              .filter((l) => l.message)
              .map((l) => ` — ${l.name}: ${l.message}`)
              .join("")}
          </span>
        </p>
      ) : null}

      <div className="mb-3 flex flex-wrap gap-1.5">
        {(data?.locations || []).length ? (
          data!.locations.map((l) => (
            <span
              key={`${l.namespace}/${l.name}`}
              className="inline-flex items-center gap-1.5 rounded-full border border-border bg-muted/60 px-2.5 py-1 text-xs font-medium text-muted-foreground"
              title={l.message}
            >
              {t("backups.storage.location")}: <strong className="text-foreground">{l.name}</strong>
              {l.provider ? <span>({l.provider})</span> : null}
              <PhaseBadge phase={l.phase} />
            </span>
          ))
        ) : data ? (
          <span className="text-xs text-muted-foreground">{t("backups.no.locations")}</span>
        ) : null}
      </div>

      <div className="max-h-[60vh] overflow-auto rounded-lg border">
        <Table>
          <TableHeader className="[&_th]:sticky [&_th]:top-0 [&_th]:z-10 [&_th]:bg-card">
            <TableRow>
              <TableHead>{t("backups.name")}</TableHead>
              <TableHead>{t("backups.phase")}</TableHead>
              <TableHead className="text-right">{t("backups.items")}</TableHead>
              <TableHead className="text-right">{t("backups.errors.warnings")}</TableHead>
              <TableHead>{t("backups.started")}</TableHead>
              <TableHead>{t("backups.expires")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {query.isPending ? (
              <TableRow>
                <TableCell colSpan={6} className="text-muted-foreground">
                  {t("backups.loading")}
                </TableCell>
              </TableRow>
            ) : query.isError ? (
              <TableRow>
                <TableCell colSpan={6} className="text-muted-foreground">
                  {errText(query.error, t("backups.failed.to.load"))}
                </TableCell>
              </TableRow>
            ) : !data?.backups.length ? (
              <TableRow>
                <TableCell colSpan={6} className="text-muted-foreground">
                  {t("backups.empty")}
                </TableCell>
              </TableRow>
            ) : (
              data.backups.map((b) => (
                <TableRow key={`${b.namespace}/${b.name}`}>
                  <TableCell>
                    <strong>{b.name}</strong>
                    {b.failureReason ? (
                      <>
                        <br />
                        <span className="text-xs" style={{ color: "var(--danger)" }}>
                          {b.failureReason}
                        </span>
                      </>
                    ) : null}
                  </TableCell>
                  <TableCell>
                    <PhaseBadge phase={b.phase} />
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {b.itemsBackedUp ?? 0}/{b.totalItems ?? 0}
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {b.errors ? (
                      <strong style={{ color: "var(--danger)" }}>{b.errors}</strong>
                    ) : (
                      b.errors ?? 0
                    )}
                    {" / "}
                    {b.warnings ?? 0}
                  </TableCell>
                  <TableCell className="text-muted-foreground">{when(b.startTimestamp)}</TableCell>
                  <TableCell className="text-muted-foreground">{ttl(b.expiration)}</TableCell>
                </TableRow>
              ))
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  );
}
