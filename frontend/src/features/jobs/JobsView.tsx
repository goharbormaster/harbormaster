import { useEffect, useState } from "react";
import { Ban, ChevronLeft, ChevronRight, Download, RefreshCw } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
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
import type { JobRecord, JobsResponse } from "./types";
import { formatDuration, formatStarted, localMidnightISO } from "./format";
import { PER_PAGE_OPTIONS, RESULT_BADGE, RESULT_LABEL, SORT_FIELDS, STATE_OPTIONS } from "./constants";
import { api, ApiError } from "@/lib/api";
import { PERMS, usePermission } from "@/lib/perms";
import { StatusBadge } from "@/components/StatusBadge";
import { DomainBadge } from "@/components/DomainBadge";
import { openDomain } from "@/lib/navigation";
import { ClusterBadge } from "@/components/ClusterBadge";
import { JobLogModal } from "./JobLogModal";
import { UserInfoModal } from "./UserInfoModal";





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
                        <ClusterBadge
                          cluster={job.cluster}
                          href={`/cluster?name=${encodeURIComponent(clusterRef)}`}
                          title={job.clusterId || ""}
                        />
                      ) : (
                        <span className="text-muted-foreground">—</span>
                      )}
                    </TableCell>
                    <TableCell>
                      {job.domain ? (
                        <DomainBadge domain={job.domain} onClick={() => openDomain(job.domain)} />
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
