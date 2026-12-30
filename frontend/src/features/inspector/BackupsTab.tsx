import { useEffect, useRef, useState, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Archive, RotateCcw, Trash2, TriangleAlert } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { EmptyState } from "@/components/EmptyState";
import { StatusBadge } from "@/components/StatusBadge";
import { SortHeader, sortRows, useTableSort } from "@/components/TableSort";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { errText } from "@/lib/errors";
import { usePermission, PERMS } from "@/lib/perms";

interface VeleroBackup {
  name: string;
  namespace?: string;
  phase?: string;
  storageLocation?: string;
  includedNamespaces?: string[];
  excludedNamespaces?: string[];
  includedResources?: string[];
  excludedResources?: string[];
  totalItems?: number;
  itemsBackedUp?: number;
  errors?: number;
  warnings?: number;
  validationErrors?: string[];
  volumeSnapshotsAttempted?: number;
  volumeSnapshotsCompleted?: number;
  failureReason?: string;
  startTimestamp?: string;
  completionTimestamp?: string;
  expiration?: string;
}

type BackupSortKey = "name" | "phase" | "items" | "errors" | "started" | "expires";

const BACKUP_SORT_VALUE: Record<BackupSortKey, (b: VeleroBackup) => string | number> = {
  name: (b) => b.name,
  phase: (b) => b.phase ?? "",
  items: (b) => b.itemsBackedUp ?? 0,
  errors: (b) => b.errors ?? 0,
  started: (b) => b.startTimestamp ?? "",
  expires: (b) => b.expiration ?? "",
};

interface VeleroLocation {
  name: string;
  namespace?: string;
  provider?: string;
  phase?: string;
  message?: string;
}

interface BackupsResponse {
  installed: boolean;
  intervalMinutes?: number;
  locations: VeleroLocation[];
  backups: VeleroBackup[];
}

// GET /api/clusters/{id}/backups/{name}/contents
interface BackupResource {
  kind: string;
  apiVersion: string;
  count: number;
  namespaces: Record<string, number>;
}

interface BackupContents {
  resources: BackupResource[];
  errors: string[];
  warnings: string[];
  logError?: string;
}

type ContentsSortKey = "kind" | "apiVersion" | "count";

const CONTENTS_SORT_VALUE: Record<ContentsSortKey, (r: BackupResource) => string | number> = {
  kind: (r) => r.kind,
  apiVersion: (r) => r.apiVersion,
  count: (r) => r.count,
};

// Auto-backup cadences (minutes) accepted by the schedule endpoint.
const AUTO_BACKUP_OPTIONS = [
  { value: "0", labelKey: "settings.off" },
  { value: "30", labelKey: "settings.30.minutes" },
  { value: "60", labelKey: "settings.1.hour" },
  { value: "360", labelKey: "vuln.6.hours" },
  { value: "1440", labelKey: "vuln.24.hours" },
] as const;

// Retention (hours) sent as the Velero Backup TTL when starting a
// backup; 720h is Velero's own default.
// ponytail: fixed presets, add a custom-hours input when someone needs
// an arbitrary TTL.
const BACKUP_RETENTION_OPTIONS = [
  { value: "24", labelKey: "backups.retention.1.day" },
  { value: "168", labelKey: "backups.retention.7.days" },
  { value: "720", labelKey: "backups.retention.30.days" },
  { value: "2160", labelKey: "backups.retention.90.days" },
  { value: "8760", labelKey: "backups.retention.365.days" },
] as const;

// Shape of GET /api/status?cluster= (cluster job snapshot).
interface JobStatus {
  state?: string;
  action?: string;
  stage?: string;
  error?: string;
}

// Velero phases mapped to the job-result badge statuses so backup and
// storage-location pills use the same styling as the Jobs view.
const PHASE_BADGE: Record<string, string> = {
  Available: "ready",
  Completed: "ready",
  InProgress: "running",
  New: "unknown",
  Deleting: "degraded",
  Unavailable: "failed",
  FailedValidation: "failed",
  Failed: "failed",
  Invalid: "failed",
  PartiallyFailed: "degraded",
  FinalizingPartiallyFailed: "degraded",
};

function PhaseBadge({ phase }: { phase?: string }) {
  const label = phase || "New";
  return <StatusBadge status={PHASE_BADGE[label] ?? "unknown"} label={label} />;
}

const when = (ts?: string) =>
  ts && new Date(ts).getFullYear() > 1 ? new Date(ts).toLocaleString() : "—";

function Detail({ label, value }: { label: string; value: ReactNode }) {
  return (
    <div className="flex justify-between gap-4 text-sm">
      <span className="text-muted-foreground">{label}</span>
      <span className="text-right">{value}</span>
    </div>
  );
}

function SelectAllCheckbox({
  checked,
  indeterminate,
  onCheckedChange,
  label,
}: {
  checked: boolean;
  indeterminate: boolean;
  onCheckedChange: (v: boolean | "indeterminate") => void;
  label: string;
}) {
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = indeterminate;
  }, [indeterminate]);
  return (
    <Checkbox
      ref={ref as never}
      checked={checked}
      aria-label={label}
      title={label}
      onCheckedChange={onCheckedChange}
    />
  );
}

// Velero stores expiration as a Go duration ("720h0m0s"); show the hour part.
function ttl(exp?: string): string {
  const hours = exp?.match(/^(\d+)h/)?.[1];
  return hours ? `${hours}h` : (exp ?? "—");
}

/**
 * Backups tab: Velero backup storage health, the Backup list, an
 * on-demand "Backup now" job and the auto-backup cadence. Restore
 * lands in a later step.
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
  const [polling, setPolling] = useState<"backup" | "restore" | null>(null);
  const [retentionHours, setRetentionHours] = useState("720");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [detailTarget, setDetailTarget] = useState<VeleroBackup | null>(null);
  const [restoreTarget, setRestoreTarget] = useState<VeleroBackup | null>(null);
  const [deleteTargets, setDeleteTargets] = useState<VeleroBackup[]>([]);
  const [restoreNamespaces, setRestoreNamespaces] = useState("");
  const [restorePVs, setRestorePVs] = useState(false);
  const backupSort = useTableSort<BackupSortKey>("started", "desc");
  const contentsSort = useTableSort<ContentsSortKey>("kind", "asc");
  const query = useQuery({
    queryKey: ["backups", refLabel],
    queryFn: () =>
      api.get<BackupsResponse>(`/api/clusters/${encodeURIComponent(refLabel)}/backups`),
  });
  const data = query.data;

  const backups = data?.backups ?? [];
  const keyOf = (b: VeleroBackup) => `${b.namespace ?? ""}/${b.name}`;
  const sortedBackups = sortRows(
    backups,
    backupSort.sortDir,
    BACKUP_SORT_VALUE[backupSort.sortKey],
  );
  const selectedBackups = backups.filter((b) => selected.has(keyOf(b)));
  const allChecked = backups.length > 0 && selectedBackups.length === backups.length;
  const toggleBackup = (key: string, checked: boolean) =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (checked) next.add(key);
      else next.delete(key);
      return next;
    });
  const toggleAll = (checked: boolean) =>
    setSelected(checked ? new Set(backups.map(keyOf)) : new Set());

  // While a backup/restore job runs, follow the cluster job snapshot and
  // refresh the list once it reaches a terminal state.
  const job = useQuery({
    queryKey: ["backup-job", refLabel],
    queryFn: () => api.get<JobStatus>(`/api/status?cluster=${encodeURIComponent(refLabel)}`),
    enabled: polling !== null,
    refetchInterval: 2000,
  });
  useEffect(() => {
    const state = job.data?.state;
    if (!polling || !state || state === "running") return;
    const kind = polling;
    setPolling(null);
    void queryClient.invalidateQueries({ queryKey: ["backups", refLabel] });
    if (state === "completed") {
      toast.success(t(kind === "restore" ? "backups.restore.completed" : "backups.completed"));
    } else {
      toast.error(
        t(kind === "restore" ? "backups.restore.failed" : "backups.failed", {
          message: job.data?.error || job.data?.stage || "",
        }),
      );
    }
  }, [polling, job.data, queryClient, refLabel, t]);

  // Backup contents + log issues are loaded only while the details
  // dialog is open; the backend caches them per backup.
  const contents = useQuery({
    queryKey: ["backup-contents", refLabel, detailTarget?.namespace, detailTarget?.name],
    queryFn: () =>
      api.get<BackupContents>(
        `/api/clusters/${encodeURIComponent(refLabel)}/backups/${encodeURIComponent(detailTarget!.name)}/contents` +
          (detailTarget!.namespace ? `?namespace=${encodeURIComponent(detailTarget!.namespace)}` : ""),
      ),
    enabled: detailTarget !== null,
  });

  const backupNow = useMutation({
    mutationFn: () =>
      api.post<{ jobId?: string }>(`/api/clusters/${encodeURIComponent(refLabel)}/backups`, {
        ttl: `${retentionHours}h`,
      }),
    onSuccess: () => {
      toast.success(t("backups.job.started"));
      setPolling("backup");
    },
    onError: (err) => toast.error(errText(err, t("backups.failed.to.start"))),
  });

  const restore = useMutation({
    mutationFn: () =>
      api.post(`/api/clusters/${encodeURIComponent(refLabel)}/restores`, {
        backupName: restoreTarget?.name,
        includedNamespaces: restoreNamespaces
          .split(",")
          .map((ns) => ns.trim())
          .filter(Boolean),
        restorePVs,
      }),
    onSuccess: () => {
      toast.success(t("backups.restore.started"));
      setRestoreTarget(null);
      setPolling("restore");
    },
    onError: (err) => toast.error(errText(err, t("backups.restore.failed.to.start"))),
  });

  const remove = useMutation({
    mutationFn: async (targets: VeleroBackup[]) => {
      for (const b of targets) {
        await api.del(
          `/api/clusters/${encodeURIComponent(refLabel)}/backups/${encodeURIComponent(b.name)}` +
            (b.namespace ? `?namespace=${encodeURIComponent(b.namespace)}` : ""),
        );
      }
    },
    onSuccess: (_data, targets) => {
      toast.success(
        targets.length > 1
          ? t("backups.deleted.many", { count: targets.length })
          : t("backups.deleted"),
      );
      setDeleteTargets([]);
      setSelected(new Set());
      void queryClient.invalidateQueries({ queryKey: ["backups", refLabel] });
    },
    onError: (err) => toast.error(errText(err, t("backups.failed.to.delete"))),
  });

  const schedule = useMutation({
    mutationFn: (intervalMinutes: number) =>
      api.post(`/api/clusters/${encodeURIComponent(refLabel)}/backups/schedule`, {
        intervalMinutes,
      }),
    onSuccess: () => {
      toast.success(t("backups.schedule.saved"));
      void queryClient.invalidateQueries({ queryKey: ["backups", refLabel] });
    },
    onError: (err) => toast.error(errText(err, t("backups.schedule.failed"))),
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
          {canWrite ? (
            <>
              <Select
                value={String(data?.intervalMinutes ?? 0)}
                onValueChange={(v) => schedule.mutate(Number(v))}
                items={AUTO_BACKUP_OPTIONS.map((o) => ({ value: o.value, label: t(o.labelKey) }))}
                disabled={schedule.isPending || !data?.installed}
              >
                <SelectTrigger className="w-40" aria-label={t("backups.schedule")}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {AUTO_BACKUP_OPTIONS.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {t(o.labelKey)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Select
                value={retentionHours}
                onValueChange={(v) => setRetentionHours(v ?? "720")}
                items={BACKUP_RETENTION_OPTIONS.map((o) => ({ value: o.value, label: t(o.labelKey) }))}
                disabled={!data?.installed}
              >
                <SelectTrigger className="w-36" aria-label={t("backups.retention")}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {BACKUP_RETENTION_OPTIONS.map((o) => (
                    <SelectItem key={o.value} value={o.value}>
                      {t(o.labelKey)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Button
                disabled={polling !== null || backupNow.isPending}
                onClick={() => backupNow.mutate()}
              >
                <Archive className="mr-1 h-4 w-4" />
                {t("backups.now")}
              </Button>
            </>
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

      <div className="mb-3 flex flex-wrap items-center gap-1.5">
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
        {canWrite && selected.size > 0 ? (
          <Button
            variant="destructive"
            size="sm"
            className="ml-auto gap-1"
            onClick={() => setDeleteTargets(selectedBackups)}
          >
            <Trash2 className="h-3.5 w-3.5" />
            {t("backups.delete.selected", { count: selected.size })}
          </Button>
        ) : null}
      </div>

      <div className="max-h-[60vh] overflow-auto rounded-lg border">
        <Table>
          <TableHeader className="[&_th]:sticky [&_th]:top-0 [&_th]:z-10 [&_th]:bg-card">
            <TableRow>
              <TableHead className="w-9 text-center">
                <SelectAllCheckbox
                  checked={allChecked}
                  indeterminate={selected.size > 0 && !allChecked}
                  onCheckedChange={(v) => toggleAll(v === true)}
                  label={t("backups.select.all")}
                />
              </TableHead>
              <TableHead>
                <SortHeader
                  label={t("backups.name")}
                  sortKey="name"
                  activeKey={backupSort.sortKey}
                  dir={backupSort.sortDir}
                  onSort={backupSort.toggleSort}
                />
              </TableHead>
              <TableHead>
                <SortHeader
                  label={t("backups.phase")}
                  sortKey="phase"
                  activeKey={backupSort.sortKey}
                  dir={backupSort.sortDir}
                  onSort={backupSort.toggleSort}
                />
              </TableHead>
              <TableHead className="text-right">
                <SortHeader
                  label={t("backups.items")}
                  sortKey="items"
                  activeKey={backupSort.sortKey}
                  dir={backupSort.sortDir}
                  onSort={backupSort.toggleSort}
                />
              </TableHead>
              <TableHead className="text-right">
                <SortHeader
                  label={t("backups.errors.warnings")}
                  sortKey="errors"
                  activeKey={backupSort.sortKey}
                  dir={backupSort.sortDir}
                  onSort={backupSort.toggleSort}
                />
              </TableHead>
              <TableHead>
                <SortHeader
                  label={t("backups.started")}
                  sortKey="started"
                  activeKey={backupSort.sortKey}
                  dir={backupSort.sortDir}
                  onSort={backupSort.toggleSort}
                />
              </TableHead>
              <TableHead>
                <SortHeader
                  label={t("backups.expires")}
                  sortKey="expires"
                  activeKey={backupSort.sortKey}
                  dir={backupSort.sortDir}
                  onSort={backupSort.toggleSort}
                />
              </TableHead>
              <TableHead className="text-right">{t("backups.actions")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {query.isPending ? (
              <TableRow>
                <TableCell colSpan={8} className="text-muted-foreground">
                  {t("backups.loading")}
                </TableCell>
              </TableRow>
            ) : query.isError ? (
              <TableRow>
                <TableCell colSpan={8} className="text-muted-foreground">
                  {errText(query.error, t("backups.failed.to.load"))}
                </TableCell>
              </TableRow>
            ) : !backups.length ? (
              <TableRow>
                <TableCell colSpan={8} className="text-muted-foreground">
                  {t("backups.empty")}
                </TableCell>
              </TableRow>
            ) : (
              sortedBackups.map((b) => {
                const key = keyOf(b);
                return (
                  <TableRow
                    key={key}
                    className="cursor-pointer"
                    onClick={() => setDetailTarget(b)}
                  >
                    <TableCell className="text-center" onClick={(e) => e.stopPropagation()}>
                      <Checkbox
                        checked={selected.has(key)}
                        aria-label={b.name}
                        onCheckedChange={(v) => toggleBackup(key, v === true)}
                      />
                    </TableCell>
                    <TableCell>
                      <button
                        type="button"
                        className="text-left font-semibold hover:underline"
                        onClick={() => setDetailTarget(b)}
                      >
                        {b.name}
                      </button>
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
                    <TableCell className="text-right" onClick={(e) => e.stopPropagation()}>
                      {canWrite ? (
                        <div className="flex justify-end gap-2">
                          <Button
                            variant="outline"
                            size="sm"
                            disabled={
                              polling !== null ||
                              restore.isPending ||
                              !["Completed", "PartiallyFailed"].includes(b.phase ?? "")
                            }
                            onClick={() => {
                              setRestoreTarget(b);
                              setRestoreNamespaces("");
                              setRestorePVs(false);
                            }}
                          >
                            <RotateCcw className="mr-1 h-3.5 w-3.5" />
                            {t("backups.restore")}
                          </Button>
                          <Button
                            variant="destructive"
                            size="sm"
                            disabled={polling !== null || remove.isPending}
                            onClick={() => setDeleteTargets([b])}
                          >
                            <Trash2 />
                            {t("backups.delete")}
                          </Button>
                        </div>
                      ) : null}
                    </TableCell>
                  </TableRow>
                );
              })
            )}
          </TableBody>
        </Table>
      </div>

      <Dialog
        open={detailTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDetailTarget(null);
        }}
      >
        <DialogContent className="sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle className="break-all">{detailTarget?.name}</DialogTitle>
            <DialogDescription>{t("backups.details.title")}</DialogDescription>
          </DialogHeader>
          {detailTarget ? (
            <div className="max-h-[60vh] space-y-1.5 overflow-y-auto pr-1">
              <Detail
                label={t("backups.phase")}
                value={<PhaseBadge phase={detailTarget.phase} />}
              />
              <Detail label={t("backups.namespace")} value={detailTarget.namespace || "—"} />
              <Detail
                label={t("backups.storage.location")}
                value={detailTarget.storageLocation || "—"}
              />
              <Detail
                label={t("backups.started")}
                value={when(detailTarget.startTimestamp)}
              />
              <Detail
                label={t("backups.completed.at")}
                value={when(detailTarget.completionTimestamp)}
              />
              <Detail label={t("backups.expires")} value={ttl(detailTarget.expiration)} />
              <Detail
                label={t("backups.items")}
                value={`${detailTarget.itemsBackedUp ?? 0}/${detailTarget.totalItems ?? 0}`}
              />
              <Detail
                label={t("backups.errors.warnings")}
                value={`${detailTarget.errors ?? 0} / ${detailTarget.warnings ?? 0}`}
              />
              <Detail
                label={t("backups.volume.snapshots")}
                value={`${detailTarget.volumeSnapshotsCompleted ?? 0}/${detailTarget.volumeSnapshotsAttempted ?? 0}`}
              />
              <Detail
                label={t("backups.included.namespaces")}
                value={
                  detailTarget.includedNamespaces?.join(", ") || t("backups.all.namespaces")
                }
              />
              {detailTarget.excludedNamespaces?.length ? (
                <Detail
                  label={t("backups.excluded.namespaces")}
                  value={detailTarget.excludedNamespaces.join(", ")}
                />
              ) : null}
              <Detail
                label={t("backups.included.resources")}
                value={detailTarget.includedResources?.join(", ") || t("backups.all.resources")}
              />
              {detailTarget.excludedResources?.length ? (
                <Detail
                  label={t("backups.excluded.resources")}
                  value={detailTarget.excludedResources.join(", ")}
                />
              ) : null}
              {detailTarget.failureReason ? (
                <div
                  className="rounded-md border p-2 text-sm"
                  style={{ borderColor: "var(--danger)", color: "var(--danger)" }}
                >
                  <div className="font-semibold">{t("backups.failure.reason")}</div>
                  <div className="break-words">{detailTarget.failureReason}</div>
                </div>
              ) : null}
              {detailTarget.validationErrors?.length ? (
                <div
                  className="rounded-md border p-2 text-sm"
                  style={{ borderColor: "var(--warn)", color: "var(--warn)" }}
                >
                  <div className="font-semibold">{t("backups.validation.errors")}</div>
                  <ul className="list-disc pl-4">
                    {detailTarget.validationErrors.map((e) => (
                      <li key={e} className="break-words">
                        {e}
                      </li>
                    ))}
                  </ul>
                </div>
              ) : null}
              {contents.data?.errors?.length ? (
                <div
                  className="rounded-md border p-2 text-sm"
                  style={{ borderColor: "var(--danger)", color: "var(--danger)" }}
                >
                  <div className="font-semibold">
                    {t("backups.errors")} ({contents.data.errors.length})
                  </div>
                  <ul className="max-h-32 space-y-1 overflow-y-auto font-mono text-xs">
                    {contents.data.errors.map((e, i) => (
                      <li key={`${i}-${e}`} className="break-words">
                        {e}
                      </li>
                    ))}
                  </ul>
                </div>
              ) : null}
              {contents.data?.warnings?.length ? (
                <div
                  className="rounded-md border p-2 text-sm"
                  style={{ borderColor: "var(--warn)", color: "var(--warn)" }}
                >
                  <div className="font-semibold">
                    {t("backups.warnings")} ({contents.data.warnings.length})
                  </div>
                  <ul className="max-h-32 space-y-1 overflow-y-auto font-mono text-xs">
                    {contents.data.warnings.map((e, i) => (
                      <li key={`${i}-${e}`} className="break-words">
                        {e}
                      </li>
                    ))}
                  </ul>
                </div>
              ) : null}
              {contents.data?.logError ? (
                <p className="text-xs text-muted-foreground">
                  {t("backups.log.unavailable", { message: contents.data.logError })}
                </p>
              ) : null}
              <div className="pt-2">
                <div className="mb-1.5 text-sm font-semibold">
                  {t("backups.contents.title")}
                </div>
                {contents.isPending ? (
                  <p className="text-xs text-muted-foreground">{t("backups.contents.loading")}</p>
                ) : contents.isError ? (
                  <p className="text-xs" style={{ color: "var(--danger)" }}>
                    {errText(contents.error, t("backups.contents.failed"))}
                  </p>
                ) : !contents.data?.resources.length ? (
                  <p className="text-xs text-muted-foreground">{t("backups.contents.empty")}</p>
                ) : (
                  <div className="max-h-60 overflow-auto rounded-md border">
                    <Table>
                      <TableHeader className="[&_th]:sticky [&_th]:top-0 [&_th]:z-10 [&_th]:bg-card">
                        <TableRow>
                          <TableHead>
                            <SortHeader
                              label={t("backups.resource")}
                              sortKey="kind"
                              activeKey={contentsSort.sortKey}
                              dir={contentsSort.sortDir}
                              onSort={contentsSort.toggleSort}
                            />
                          </TableHead>
                          <TableHead>
                            <SortHeader
                              label={t("backups.api.version")}
                              sortKey="apiVersion"
                              activeKey={contentsSort.sortKey}
                              dir={contentsSort.sortDir}
                              onSort={contentsSort.toggleSort}
                            />
                          </TableHead>
                          <TableHead>{t("backups.namespaces")}</TableHead>
                          <TableHead className="text-right">
                            <SortHeader
                              label={t("backups.items")}
                              sortKey="count"
                              activeKey={contentsSort.sortKey}
                              dir={contentsSort.sortDir}
                              onSort={contentsSort.toggleSort}
                            />
                          </TableHead>
                        </TableRow>
                      </TableHeader>
                      <TableBody>
                        {sortRows(
                          contents.data.resources,
                          contentsSort.sortDir,
                          CONTENTS_SORT_VALUE[contentsSort.sortKey],
                        ).map((res) => (
                          <TableRow key={`${res.apiVersion}/${res.kind}`}>
                            <TableCell className="font-medium">{res.kind}</TableCell>
                            <TableCell className="text-muted-foreground">
                              {res.apiVersion}
                            </TableCell>
                            <TableCell className="whitespace-normal break-words text-xs text-muted-foreground">
                              {Object.entries(res.namespaces)
                                .sort(([a], [b]) => a.localeCompare(b))
                                .map(
                                  ([ns, count]) =>
                                    `${ns || t("backups.cluster.scoped")} (${count})`,
                                )
                                .join(", ")}
                            </TableCell>
                            <TableCell className="text-right tabular-nums">{res.count}</TableCell>
                          </TableRow>
                        ))}
                      </TableBody>
                    </Table>
                  </div>
                )}
              </div>
            </div>
          ) : null}
          <DialogFooter>
            <Button variant="outline" onClick={() => setDetailTarget(null)}>
              {t("common.close")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={deleteTargets.length > 0}
        onOpenChange={(open) => {
          if (!open) setDeleteTargets([]);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("backups.delete.title")}</DialogTitle>
            <DialogDescription>
              {deleteTargets.length > 1
                ? t("backups.delete.selected.confirm", { count: deleteTargets.length })
                : t("backups.delete.confirm", { name: deleteTargets[0]?.name ?? "" })}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDeleteTargets([])}>
              {t("common.cancel")}
            </Button>
            <Button
              variant="destructive"
              disabled={remove.isPending}
              onClick={() => remove.mutate(deleteTargets)}
            >
              <Trash2 />
              {t("backups.delete")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={restoreTarget !== null}
        onOpenChange={(open) => {
          if (!open) setRestoreTarget(null);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("backups.restore.title")}</DialogTitle>
            <DialogDescription>
              {t("backups.restore.description", { name: restoreTarget?.name ?? "" })}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <div className="space-y-1.5">
              <Label htmlFor="restore-namespaces">{t("backups.restore.namespaces")}</Label>
              <Input
                id="restore-namespaces"
                value={restoreNamespaces}
                onChange={(e) => setRestoreNamespaces(e.target.value)}
                placeholder={t("backups.restore.namespaces.hint")}
              />
            </div>
            <label className="flex items-center gap-2 text-sm">
              <Checkbox
                checked={restorePVs}
                onCheckedChange={(v) => setRestorePVs(v === true)}
              />
              {t("backups.restore.pvs")}
            </label>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setRestoreTarget(null)}>
              {t("backups.restore.cancel")}
            </Button>
            <Button disabled={restore.isPending} onClick={() => restore.mutate()}>
              <RotateCcw className="mr-1 h-4 w-4" />
              {t("backups.restore.confirm")}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
