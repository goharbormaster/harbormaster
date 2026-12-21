import { useEffect, useMemo, useState } from "react";
import { ArrowUpRight, Ban, ChevronLeft, ChevronRight, Download, RefreshCw } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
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
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import { PERMS, usePermission } from "@/lib/perms";
import { StatusBadge } from "@/features/clusters/StatusBadge";
import { LogLines } from "@/components/LogLines";

interface JobRecord {
  id: string;
  cluster?: string;
  clusterId?: string;
  domain?: string;
  user?: string;
  provider?: string;
  subject?: string;
  groups?: string[];
  action?: string;
  appId?: string;
  appName?: string;
  state?: string;
  error?: string;
  startedAt?: string;
  finishedAt?: string;
  logs?: string[];
}

interface JobsResponse {
  jobs?: JobRecord[];
  total?: number;
}

interface DirectoryUser {
  id: string;
  username?: string;
  displayName?: string;
  email?: string;
  title?: string;
  firstName?: string;
  lastName?: string;
  provider?: string;
  disabled?: boolean;
  groups?: string[];
}

interface DirectoryGroup {
  name: string;
  permissions?: string[];
}

const RESULT_BADGE: Record<string, string> = {
  completed: "ready",
  running: "running",
  failed: "failed",
  cancelled: "cancelled",
};

const RESULT_LABEL: Record<string, string> = {
  completed: "cluster.completed",
  running: "jobs.running",
  failed: "cluster.failed",
  cancelled: "jobs.cancelled",
};

const STATE_OPTIONS = [
  { value: "", labelKey: "jobs.all.results" },
  { value: "running", labelKey: "jobs.running" },
  { value: "completed", labelKey: "cluster.completed" },
  { value: "failed", labelKey: "cluster.failed" },
  { value: "cancelled", labelKey: "jobs.cancelled" },
] as const;

const PER_PAGE_OPTIONS = ["10", "25", "50", "100"];

const SORT_FIELDS = [
  { field: "cluster", labelKey: "jobs.cluster" },
  { field: "domain", labelKey: "jobs.domain" },
  { field: "user", labelKey: "jobs.user" },
  { field: "action", labelKey: "jobs.action" },
  { field: "state", labelKey: "jobs.result" },
  { field: "startedAt", labelKey: "jobs.started" },
] as const;

function formatStarted(iso: string | undefined, t: (k: string) => string): string {
  if (!iso) return "—";
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString();
  void t;
}

function formatDuration(job: JobRecord): string {
  if (!job.finishedAt || !job.startedAt) return "";
  const secs = Math.round((new Date(job.finishedAt).getTime() - new Date(job.startedAt).getTime()) / 1000);
  if (Number.isNaN(secs) || secs < 0) return "";
  if (secs < 60) return `${secs}s`;
  const mins = Math.floor(secs / 60);
  if (mins < 60) return `${mins}m ${secs % 60}s`;
  const hrs = Math.floor(mins / 60);
  return `${hrs}h ${mins % 60}m`;
}

function localMidnightISO(value: string, plusDays: number): string | null {
  const parts = value.split("-").map(Number);
  if (parts.length !== 3 || parts.some(Number.isNaN)) return null;
  return new Date(parts[0], parts[1] - 1, parts[2] + plusDays).toISOString();
}

/**
 * Jobs view (legacy js/jobs.js parity): persisted job history with
 * server-side filtering (cluster/user/state/date range), sorting,
 * pagination, job-log modal with live tail + copy, and the user
 * info modal (directory-enriched identity snapshot).
 */
export function JobsView() {
  const { t } = useT();
  const [filterCluster, setFilterCluster] = useState("");
  const [filterDomain, setFilterDomain] = useState("");
  const [filterUser, setFilterUser] = useState("");
  const [filterState, setFilterState] = useState("");
  const [fromDate, setFromDate] = useState("");
  const [toDate, setToDate] = useState("");
  const [applied, setApplied] = useState({
    cluster: "",
    domain: "",
    user: "",
    state: "",
    from: "",
    to: "",
  });
  const [limit, setLimit] = useState(25);
  const [offset, setOffset] = useState(0);
  const [sort, setSort] = useState("startedAt");
  const [dir, setDir] = useState<"asc" | "desc">("desc");
  const [logJobId, setLogJobId] = useState<string | null>(null);
  const [userJob, setUserJob] = useState<JobRecord | null>(null);

  // Debounced text filters (legacy 250ms).
  useEffect(() => {
    const timer = window.setTimeout(() => {
      setApplied({ cluster: filterCluster.trim(), domain: filterDomain.trim(), user: filterUser.trim(), state: filterState, from: fromDate, to: toDate });
      setOffset(0);
    }, 250);
    return () => window.clearTimeout(timer);
  }, [filterCluster, filterDomain, filterUser, filterState, fromDate, toDate]);

  const jobsQuery = useQuery<JobsResponse>({
    queryKey: ["jobs", applied, limit, offset, sort, dir],
    queryFn: async () => {
      const params = new URLSearchParams({
        limit: String(limit),
        offset: String(offset),
        sort,
        dir,
      });
      if (applied.cluster) params.set("cluster", applied.cluster);
      if (applied.domain) params.set("domain", applied.domain);
      if (applied.user) params.set("user", applied.user);
      if (applied.state) params.set("state", applied.state);
      if (applied.from) {
        const v = localMidnightISO(applied.from, 0);
        if (v) params.set("from", v);
      }
      if (applied.to) {
        const v = localMidnightISO(applied.to, 1);
        if (v) params.set("to", v);
      }
      return api.get<JobsResponse>(`/api/jobs?${params.toString()}`);
    },
  });

  const queryClient = useQueryClient();

  // Audit export: downloads the filtered job history (same filters
  // as the list) as JSON (incl. settings-change events) or CSV.
  const exportJobs = (format: "json" | "csv") => {
    const params = new URLSearchParams({ format, sort, dir });
    if (applied.cluster) params.set("cluster", applied.cluster);
    if (applied.domain) params.set("domain", applied.domain);
    if (applied.user) params.set("user", applied.user);
    if (applied.state) params.set("state", applied.state);
    if (applied.from) {
      const v = localMidnightISO(applied.from, 0);
      if (v) params.set("from", v);
    }
    if (applied.to) {
      const v = localMidnightISO(applied.to, 1);
      if (v) params.set("to", v);
    }
    const a = document.createElement("a");
    a.href = `/api/jobs/export?${params.toString()}`;
    a.download = `harbormaster-jobs-export.${format}`;
    document.body.appendChild(a);
    a.click();
    a.remove();
  };

  const canCancelJob = usePermission(PERMS.jobsCancel);
  const cancelMutation = useMutation({
    mutationFn: (id: string) =>
      api.post(`/api/jobs/${encodeURIComponent(id)}/cancel`, {}),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ["jobs"] });
    },
    onError: (err) => {
      toast.error(err instanceof ApiError ? err.body || err.message : String(err));
    },
  });

  const rows = jobsQuery.data?.jobs ?? [];
  const total = jobsQuery.data?.total ?? rows.length;
  const page = Math.floor(offset / limit) + 1;
  const totalPages = Math.max(1, Math.ceil(total / limit));

  const onSort = (field: string) => {
    if (sort === field) {
      setDir((d) => (d === "asc" ? "desc" : "asc"));
    } else {
      setSort(field);
      setDir(field === "startedAt" ? "desc" : "asc");
    }
    setOffset(0);
  };

  return (
    <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
      <div className="mb-1 flex items-center justify-between gap-2">
        <h1 className="text-lg font-semibold">{t("jobs.jobs")}</h1>
        <div className="flex gap-2">
          <Button
            variant="outline"
            size="sm"
            className="gap-1"
            onClick={() => exportJobs("json")}
          >
            <Download className="h-3.5 w-3.5" />
            {t("jobs.export.json")}
          </Button>
          <Button
            variant="outline"
            size="sm"
            className="gap-1"
            onClick={() => exportJobs("csv")}
          >
            <Download className="h-3.5 w-3.5" />
            {t("jobs.export.csv")}
          </Button>
          <Button
            variant="outline"
            size="sm"
            className="gap-1"
            onClick={() => void jobsQuery.refetch()}
          >
            <RefreshCw className="h-3.5 w-3.5" />
            {t("jobs.refresh")}
          </Button>
        </div>
      </div>
      <p className="mb-4 text-sm text-muted-foreground">
        {t("jobs.history.of.cluster.workflows.and.app")}
      </p>

      <div className="mb-4 flex flex-wrap items-end gap-3">
        <div className="grid gap-1.5">
          <Label>{t("jobs.cluster")}</Label>
          <Input
            value={filterCluster}
            placeholder={t("common.filter.by.cluster")}
            aria-label={t("jobs.cluster")}
            onChange={(e) => setFilterCluster(e.target.value)}
          />
        </div>
        <div className="grid gap-1.5">
          <Label>{t("jobs.domain")}</Label>
          <Input
            value={filterDomain}
            placeholder={t("common.filter.by.domain")}
            aria-label={t("jobs.domain")}
            onChange={(e) => setFilterDomain(e.target.value)}
          />
        </div>
        <div className="grid gap-1.5">
          <Label>{t("jobs.user")}</Label>
          <Input
            value={filterUser}
            placeholder={t("common.filter.by.user")}
            aria-label={t("jobs.user")}
            onChange={(e) => setFilterUser(e.target.value)}
          />
        </div>
        <div className="grid gap-1.5">
          <Label>{t("jobs.result")}</Label>
          <Select
            value={filterState}
            items={STATE_OPTIONS.map((o) => ({ value: o.value, label: t(o.labelKey) }))}
            onValueChange={(v) => setFilterState(v ?? "")}
          >
            <SelectTrigger className="w-40" aria-label={t("jobs.result")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {STATE_OPTIONS.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {t(o.labelKey)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="grid gap-1.5">
          <Label>{t("jobs.from")}</Label>
          <Input
            type="date"
            value={fromDate}
            aria-label={t("jobs.from")}
            onChange={(e) => setFromDate(e.target.value)}
          />
        </div>
        <div className="grid gap-1.5">
          <Label>{t("jobs.to")}</Label>
          <Input
            type="date"
            value={toDate}
            aria-label={t("jobs.to")}
            onChange={(e) => setToDate(e.target.value)}
          />
        </div>
        <div className="grid gap-1.5">
          <Label>{t("jobs.per.page")}</Label>
          <Select
            value={String(limit)}
            items={PER_PAGE_OPTIONS.map((n) => ({ value: n, label: n }))}
            onValueChange={(v) => {
              if (v) {
                setLimit(Number(v) || 25);
                setOffset(0);
              }
            }}
          >
            <SelectTrigger className="w-24" aria-label={t("jobs.per.page")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {PER_PAGE_OPTIONS.map((n) => (
                <SelectItem key={n} value={n}>
                  {n}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>

      <div className="rounded-lg border">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t("jobs.job.id")}</TableHead>
              {SORT_FIELDS.map(({ field, labelKey }) => (
                <TableHead
                  key={field}
                  className="cursor-pointer select-none"
                  title={t("common.sort")}
                  onClick={() => onSort(field)}
                >
                  {t(labelKey)}{" "}
                  <span className="text-muted-foreground">
                    {sort === field ? (dir === "asc" ? "▲" : "▼") : "↕"}
                  </span>
                </TableHead>
              ))}
            </TableRow>
          </TableHeader>
          <TableBody>
            {jobsQuery.isPending ? (
              <TableRow>
                <TableCell colSpan={7} className="text-muted-foreground">
                  {t("jobs.loading.jobs")}
                </TableCell>
              </TableRow>
            ) : jobsQuery.isError ? (
              <TableRow>
                <TableCell colSpan={7} className="text-muted-foreground">
                  {jobsQuery.error instanceof Error
                    ? jobsQuery.error.message
                    : t("jobs.failed.to.load.jobs")}
                </TableCell>
              </TableRow>
            ) : rows.length === 0 ? (
              <TableRow>
                <TableCell colSpan={7} className="text-muted-foreground">
                  {t("jobs.no.jobs.found")}
                </TableCell>
              </TableRow>
            ) : (
              rows.map((job) => {
                const duration = formatDuration(job);
                const actionText =
                  job.appName || job.appId
                    ? `${job.action || ""} · ${job.appName || job.appId}`
                    : job.action || "—";
                const clusterRef = job.clusterId || job.cluster || "";
                const userInitials =
                  (job.user || "")
                    .trim()
                    .split(/\s+/)
                    .slice(0, 2)
                    .map((w) => w[0]?.toUpperCase() ?? "")
                    .join("") || "?";
                const badge = (
                  <StatusBadge
                    status={RESULT_BADGE[job.state || ""] || "unknown"}
                    label={t(RESULT_LABEL[job.state || ""] || job.state || "")}
                  />
                );
                return (
                  <TableRow key={job.id} title={job.error || undefined}>
                    <TableCell className="text-muted-foreground">
                      {job.id ? (
                        <button
                          type="button"
                          className="rounded px-1 py-0.5 font-mono text-xs text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
                          title={t("jobs.view.job.log")}
                          onClick={() => setLogJobId(job.id)}
                        >
                          {job.id.slice(0, 8)}
                        </button>
                      ) : (
                        "—"
                      )}
                    </TableCell>
                    <TableCell>
                      {job.cluster ? (
                        <a
                          href={`/cluster?name=${encodeURIComponent(clusterRef)}`}
                          title={job.clusterId || ""}
                          className="group inline-flex items-center gap-1 font-medium text-foreground underline-offset-4 decoration-primary/60 transition-colors hover:text-primary hover:underline"
                        >
                          {job.cluster}
                          <ArrowUpRight className="size-3.5 text-primary opacity-0 transition-opacity group-hover:opacity-100" />
                        </a>
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                    </TableCell>
                    <TableCell>
                      {job.domain ? (
                        <span className="rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground">
                          {job.domain}
                        </span>
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                    </TableCell>
                    <TableCell>
                      {job.user ? (
                        <button
                          type="button"
                          className="inline-flex items-center gap-1.5 rounded-full border border-border/70 bg-muted/40 py-0.5 pr-2 pl-0.5 transition-colors hover:border-primary/50 hover:bg-accent"
                          title={t("jobs.view.user.information")}
                          onClick={() => setUserJob(job)}
                        >
                          <span className="flex size-5 items-center justify-center rounded-full bg-primary/15 text-[10px] font-semibold text-primary">
                            {userInitials}
                          </span>
                          <span className="text-sm font-medium">{job.user}</span>
                        </button>
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                      {job.provider ? (
                        <span className="ml-1.5 rounded-full border border-border/70 px-1.5 py-px align-middle text-[10px] leading-4 text-muted-foreground">
                          {job.provider}
                        </span>
                      ) : null}
                    </TableCell>
                    <TableCell>{actionText}</TableCell>
                    <TableCell>
                      <div className="flex items-center gap-1.5">
                        <button
                          type="button"
                          title={t("jobs.view.job.log")}
                          onClick={() => job.id && setLogJobId(job.id)}
                        >
                          {badge}
                        </button>
                        {job.state === "running" && job.id && canCancelJob ? (
                          <Button
                            variant="outline"
                            size="sm"
                            className="h-6 gap-1 px-2 text-xs"
                            disabled={cancelMutation.isPending}
                            onClick={() => cancelMutation.mutate(job.id as string)}
                          >
                            <Ban className="h-3 w-3" />
                            {t("common.cancel")}
                          </Button>
                        ) : null}
                      </div>
                    </TableCell>
                    <TableCell className="text-muted-foreground">
                      {formatStarted(job.startedAt, t)}
                      {duration ? <span> ({duration})</span> : null}
                    </TableCell>
                  </TableRow>
                );
              })
            )}
          </TableBody>
        </Table>
      </div>

      <div className="mt-3 flex items-center justify-end gap-2">
        <span className="text-sm text-muted-foreground">
          {t("jobs.page.of.jobs.page.totalPages.count", { page, totalPages, count: total })}
        </span>
        <Button
          variant="outline"
          size="icon"
          disabled={offset <= 0}
          aria-label="Previous page"
          onClick={() => setOffset((o) => Math.max(0, o - limit))}
        >
          <ChevronLeft className="h-4 w-4" />
        </Button>
        <Button
          variant="outline"
          size="icon"
          disabled={offset + limit >= total}
          aria-label="Next page"
          onClick={() => setOffset((o) => o + limit)}
        >
          <ChevronRight className="h-4 w-4" />
        </Button>
      </div>

      <JobLogModal jobId={logJobId} onClose={() => setLogJobId(null)} />
      <UserInfoModal job={userJob} onClose={() => setUserJob(null)} />
    </main>
  );
}

function JobLogModal({ jobId, onClose }: { jobId: string | null; onClose: () => void }) {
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
          <Button variant="outline" onClick={() => void copyLogs()}>
            {t("jobs.copy.logs")}
          </Button>
          <Button onClick={onClose}>{t("jobs.close")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function UserInfoModal({ job, onClose }: { job: JobRecord | null; onClose: () => void }) {
  const { t } = useT();
  const usersQuery = useQuery<{ users?: DirectoryUser[] }>({
    queryKey: ["users"],
    queryFn: () => api.get<{ users?: DirectoryUser[] }>("/api/users"),
    enabled: job !== null,
    retry: false,
  });
  const groupsQuery = useQuery<{ groups?: DirectoryGroup[] }>({
    queryKey: ["groups"],
    queryFn: () => api.get<{ groups?: DirectoryGroup[] }>("/api/groups"),
    enabled: job !== null,
    retry: false,
  });

  const canReadDomains = usePermission(PERMS.domainsRead);
  const domainsQuery = useQuery<{ domain: string; users?: string[]; groups?: string[]; localGroups?: string[] }[]>({
    queryKey: ["domains"],
    queryFn: () => api.get<{ domain: string; users?: string[]; groups?: string[]; localGroups?: string[] }[]>("/api/domains"),
    enabled: job !== null && canReadDomains,
    retry: false,
  });

  const users = usersQuery.data?.users ?? [];
  const groupsList = groupsQuery.data?.groups ?? [];
  const managedID = job?.subject?.startsWith("user:") ? job.subject.slice("user:".length) : "";
  const directoryUser =
    job
      ? users.find((u) => (managedID && u.id === managedID) || u.username === job.user) ?? null
      : null;

  const memberGroupSet = new Set(
    (directoryUser?.groups ?? job?.groups ?? []).map((g) => g.toLowerCase()),
  );
  const memberDomains = (domainsQuery.data ?? [])
    .filter((d) =>
      directoryUser
        ? d.users?.includes(directoryUser.id) ||
          d.localGroups?.some((g) => memberGroupSet.has(g.toLowerCase()))
        : d.groups?.some((g) => memberGroupSet.has(g.toLowerCase())),
    )
    .map((d) => d.domain);

  const displayName = directoryUser?.displayName || "";
  const fullName = [directoryUser?.firstName, directoryUser?.lastName].filter(Boolean).join(" ");
  const groups = directoryUser?.groups?.length ? directoryUser.groups : job?.groups || [];
  const permissions = useMemo(() => {
    if (!directoryUser || !groupsList.length) return [] as string[];
    const byName = new Map(groupsList.map((g) => [g.name, g]));
    const out: string[] = [];
    for (const gname of directoryUser.groups || []) {
      for (const p of byName.get(gname)?.permissions || []) {
        if (!out.includes(p)) out.push(p);
      }
    }
    return out;
  }, [directoryUser, groupsList]);

  const rows: [string, string][] = job
    ? ([
        [t("jobs.username"), directoryUser?.username || job.user || ""],
        [t("jobs.display.name"), displayName || fullName],
        [t("jobs.email"), directoryUser?.email || ""],
        [t("vuln.title"), directoryUser?.title || ""],
        [t("jobs.provider"), job.provider || (directoryUser ? "managed" : "")],
        [t("jobs.subject"), job.subject || ""],
        [t("jobs.groups"), groups.length ? groups.join(", ") : ""],
        [t("user.domains"), memberDomains.join(", ")],
        [t("jobs.permissions"), permissions.length ? permissions.join(", ") : ""],
        [t("jobs.disabled"), directoryUser ? String(Boolean(directoryUser.disabled)) : ""],
      ] as [string, string][]).filter(([, v]) => v !== "")
    : [];

  return (
    <Dialog
      open={job !== null}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{t("jobs.user.information")}</DialogTitle>
        </DialogHeader>
        <dl className="grid gap-x-4 gap-y-2 text-sm sm:grid-cols-[140px_1fr]">
          {rows.map(([label, value]) => (
            <div key={label} className="contents">
              <dt className="text-muted-foreground">{label}:</dt>
              <dd className="break-words">{value}</dd>
            </div>
          ))}
        </dl>
        {!directoryUser && job ? (
          <p className="text-sm text-muted-foreground">
            {t("jobs.no.directory.record.available.external.identity")}
          </p>
        ) : null}
        <DialogFooter>
          <Button onClick={onClose}>{t("jobs.close")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
