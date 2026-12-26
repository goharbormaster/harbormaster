import { useEffect, useRef, useState } from "react";
import { ArrowLeft, CircleCheck, ScanSearch } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Label } from "@/components/ui/label";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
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
import { SortHeader, sortRows, useTableSort } from "@/components/TableSort";
import { usePermission, PERMS } from "@/lib/perms";
import { api } from "@/lib/api";
import type { AppJobStatus } from "@/lib/apps";
import { errText } from "@/lib/errors";

const SEVERITY_STYLE: Record<string, string> = {
  CRITICAL: "var(--danger)",
  HIGH: "color-mix(in oklch, var(--danger) 65%, var(--warn))",
  MEDIUM: "var(--warn)",
  LOW: "var(--primary)",
  UNKNOWN: "var(--muted)",
};

interface VulnUsage {
  namespace?: string;
  workload?: string;
  pod?: string;
  container?: string;
}

interface VulnFinding {
  id?: string;
  severity?: string;
  pkgName?: string;
  pkgPath?: string;
  target?: string;
  installedVersion?: string;
  fixedVersion?: string;
  title?: string;
  description?: string;
  cvssScore?: number;
  cvssSource?: string;
  cvssVector?: string;
  publishedDate?: string;
  lastModifiedDate?: string;
  primaryLink?: string;
  references?: string[];
}

interface VulnImage {
  image?: string;
  ref?: string;
  imageId?: string;
  error?: string;
  counts?: Record<string, number>;
  usages?: VulnUsage[];
  vulnerabilities?: VulnFinding[];
}

interface VulnCounts {
  total?: number;
  critical?: number;
  high?: number;
  medium?: number;
  low?: number;
  unknown?: number;
}

interface VulnResult {
  scanned?: boolean;
  scannedAt?: string;
  imagesScanned?: number;
  imagesWithVulns?: number;
  binaryAvailable?: boolean;
  binaryVersion?: string;
  binarySource?: string;
  error?: string;
  totals?: VulnCounts;
  autoScanIntervalMinutes?: number;
  items?: VulnImage[];
}

const AUTO_SCAN_OPTIONS = [
  { value: "0", labelKey: "settings.off" },
  { value: "30", labelKey: "settings.30.minutes" },
  { value: "60", labelKey: "settings.1.hour" },
  { value: "360", labelKey: "vuln.6.hours" },
  { value: "1440", labelKey: "vuln.24.hours" },
] as const;

function SevBadge({ severity }: { severity?: string }) {
  const sev = String(severity || "UNKNOWN").toUpperCase();
  const bg = SEVERITY_STYLE[sev] || SEVERITY_STYLE.UNKNOWN;
  return (
    <span
      className="inline-block rounded-full px-2 py-0.5 text-[11px] font-semibold"
      style={{
        background: `color-mix(in oklch, ${bg} 16%, transparent)`,
        border: `1px solid color-mix(in oklch, ${bg} 45%, transparent)`,
        color: bg,
      }}
    >
      {sev}
    </span>
  );
}

interface UsageEntry {
  key: string;
  label: string;
  usage: VulnUsage;
}

function usageEntries(usages: VulnUsage[] | undefined): UsageEntry[] {
  const seen = new Set<string>();
  const out: UsageEntry[] = [];
  for (const u of usages || []) {
    const key = `${u.namespace || ""}/${u.workload || u.pod || ""}`;
    if (seen.has(key)) continue;
    seen.add(key);
    out.push({ key, label: key, usage: u });
  }
  return out;
}

function FieldRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="mb-1.5 grid grid-cols-[170px_1fr] gap-x-3.5 text-sm">
      <strong>{label}</strong>
      <span className="break-words">{children}</span>
    </div>
  );
}

/**
 * Image Vulnerabilities tab (legacy inspector/vulnerabilities.js
 * parity): Trivy results per unique image with severity counts,
 * image findings modal with CVE detail drill-down, manual scan +
 * tracked-job polling (incl. ticker-started scan toast), and the
 * per-cluster auto-scan interval combobox.
 */
export function VulnsTab({
  refLabel,
  onOpenResource,
}: {
  refLabel: string;
  /** Deep-links a "used by" workload to the resources tab. */
  onOpenResource?: (target: { namespace?: string; pod?: string; workload?: string }) => void;
}) {
  const { t } = useT();
  const canWriteVulns = usePermission(PERMS.resourcesWrite);
  const queryClient = useQueryClient();
  const [polling, setPolling] = useState(false);
  // True until the mount-time status check finishes: the scan button
  // stays blocked so a manual scan cannot race a running one.
  const [resumePending, setResumePending] = useState(true);
  const [stageText, setStageText] = useState<string | null>(null);
  const [modalImageIdx, setModalImageIdx] = useState<number | null>(null);
  const [modalVuln, setModalVuln] = useState<VulnFinding | null>(null);
  const [sevFilter, setSevFilter] = useState<string | null>(null);
  const notifiedRef = useRef(false);
  const pollTimerRef = useRef<number | undefined>(undefined);

  const resultsQuery = useQuery<VulnResult>({
    queryKey: ["vuln-results", refLabel],
    queryFn: () =>
      api.get<VulnResult>(`/api/clusters/${encodeURIComponent(refLabel)}/vulnerabilities`),
  });
  const result = resultsQuery.data;

  const stopPolling = () => {
    if (pollTimerRef.current) {
      window.clearInterval(pollTimerRef.current);
      pollTimerRef.current = undefined;
    }
    setPolling(false);
    setStageText(null);
  };

  const startPolling = (alreadyNotified: boolean) => {
    stopPolling();
    notifiedRef.current = alreadyNotified;
    setPolling(true);
    pollTimerRef.current = window.setInterval(async () => {
      try {
        const st = await api.get<AppJobStatus>(
          `/api/clusters/${encodeURIComponent(refLabel)}/vulnerabilities/status`,
        );
        if (!st || st.state === "running") {
          if (st?.stage) {
            setStageText(t("vuln.scanning.stage", { stage: st.stage }));
          }
          if (st && !notifiedRef.current) {
            notifiedRef.current = true;
            toast.success(t("vuln.vulnerability.scan.started.progress.in.the"));
          }
          return;
        }
        stopPolling();
        if (st.state === "failed") {
          toast.error(
            t("vuln.vulnerability.scan.failed.message", {
              message: st.error || st.stage || "",
            }),
          );
        } else if (st.state === "completed") {
          toast.success(t("vuln.vulnerability.scan.completed"));
        }
        void queryClient.invalidateQueries({ queryKey: ["vuln-results", refLabel] });
      } catch {
        /* keep polling on transient errors */
      }
    }, 3000);
  };

  useEffect(() => () => stopPolling(), []);

  // Resume watching a still-running scan on mount.
  useEffect(() => {
    let cancelled = false;
    setResumePending(true);
    (async () => {
      try {
        const st = await api.get<AppJobStatus>(
          `/api/clusters/${encodeURIComponent(refLabel)}/vulnerabilities/status`,
        );
        if (!cancelled && st?.state === "running") startPolling(false);
      } catch {
        /* best effort */
      } finally {
        if (!cancelled) setResumePending(false);
      }
    })();
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [refLabel]);

  const scanMutation = useMutation({
    mutationFn: async () =>
      api.post(`/api/clusters/${encodeURIComponent(refLabel)}/vulnerabilities/scan`),
    onSuccess: () => {
      toast.success(t("vuln.vulnerability.scan.started.progress.in.the"));
      setStageText(t("vuln.scanning.images.with.trivy.first.scan"));
      startPolling(true);
    },
    onError: (err) => toast.error(errText(err, t("vuln.failed.to.start.vulnerability.scan"))),
  });

  const autoScanMutation = useMutation({
    mutationFn: async (minutes: number) =>
      api.post<{ intervalMinutes?: number }>(
        `/api/clusters/${encodeURIComponent(refLabel)}/vulnerabilities/auto-scan`,
        { intervalMinutes: minutes },
      ),
    onSuccess: (resp) => {
      toast.success(t("vuln.auto.scan.interval.updated"));
      queryClient.setQueryData<VulnResult>(["vuln-results", refLabel], (prev) =>
        prev ? { ...prev, autoScanIntervalMinutes: resp?.intervalMinutes ?? prev.autoScanIntervalMinutes } : prev,
      );
    },
    onError: (err) => {
      toast.error(errText(err, t("vuln.failed.to.update.auto.scan.interval")));
      void queryClient.invalidateQueries({ queryKey: ["vuln-results", refLabel] });
    },
  });

  const statusText = (() => {
    if (stageText) return stageText;
    if (!result) return "";
    if (!result.scanned) {
      return result.binaryAvailable
        ? t("vuln.trivy.ready.no.scan.results.yet.version.source", {
            version: result.binaryVersion || "",
            source: result.binarySource || "",
          })
        : t("vuln.trivy.will.be.downloaded.automatically.on");
    }
    let text = t("vuln.last.scan.image.s.scanned.trivy.when.images", {
      when: result.scannedAt || "—",
      images: result.imagesScanned || 0,
      version: result.binaryVersion || "",
      source: result.binarySource || "",
    });
    if (result.error) text += ` · ${t("vuln.error.message", { message: result.error })}`;
    return text;
  })();

  const totals = result?.totals || {};
  const chips: [string, number, string | undefined][] = [
    [t("vuln.total.vulnerabilities"), totals.total || 0, undefined],
    [t("vuln.critical"), totals.critical || 0, "CRITICAL"],
    [t("vuln.high"), totals.high || 0, "HIGH"],
    [t("vuln.medium"), totals.medium || 0, "MEDIUM"],
    [t("vuln.low"), totals.low || 0, "LOW"],
    [t("update.unknown"), totals.unknown || 0, "UNKNOWN"],
    [t("vuln.images.with.vulnerabilities"), result?.imagesWithVulns || 0, undefined],
  ];

  const modalImage = modalImageIdx !== null ? (result?.items || [])[modalImageIdx] : undefined;

  const countCell = (n: number) =>
    n > 0 ? <strong>{n}</strong> : <span className="text-muted-foreground">0</span>;

  return (
    <div>
      <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-base font-semibold">{t("vuln.image.vulnerabilities")}</h3>
        <div className="flex items-center gap-2">
          <Label htmlFor="vuln-auto-scan">{t("vuln.auto.scan.interval")}</Label>
          <Select
            disabled={!canWriteVulns}
            value={String(result?.autoScanIntervalMinutes || 0)}
            items={AUTO_SCAN_OPTIONS.map((o) => ({ value: o.value, label: t(o.labelKey) }))}
            onValueChange={(v) => {
              if (v === null) return;
              // Re-selecting the current interval would toast "updated" for
              // an unchanged value.
              if (Number(v) === (result?.autoScanIntervalMinutes || 0)) return;
              autoScanMutation.mutate(Number(v));
            }}
          >
            <SelectTrigger id="vuln-auto-scan" className="w-36" aria-label={t("vuln.auto.scan.interval")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {AUTO_SCAN_OPTIONS.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {t(o.labelKey)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          {canWriteVulns ? (
            <Button
              disabled={resumePending || polling || scanMutation.isPending}
              onClick={() => scanMutation.mutate()}
            >
              <ScanSearch className="mr-1 h-4 w-4" />
              Scan images
            </Button>
          ) : null}
        </div>
      </div>
      <p className="text-xs text-muted-foreground">
        {t("vuln.automatic.scans.run.in.the.background")}
      </p>
      <p className="mt-1 text-sm text-muted-foreground">
        {t("vuln.every.unique.container.image.used.by")}
      </p>
      {statusText ? <p className="mt-2 text-sm text-muted-foreground">{statusText}</p> : null}

      {result?.scanned ? (
        <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
          {chips.map(([label, value, sev]) => {
            const active = sev !== undefined && sevFilter === sev;
            if (!sev) {
              return (
                <span
                  key={label}
                  className="inline-flex items-center gap-1.5 rounded-full border border-border bg-muted/60 px-2.5 py-1 text-xs font-medium text-muted-foreground"
                >
                  {label}
                  <span className="font-mono text-[13px] font-semibold tabular-nums text-foreground">
                    {value}
                  </span>
                </span>
              );
            }
            const color = SEVERITY_STYLE[sev];
            return (
              <button
                key={label}
                type="button"
                aria-pressed={active}
                onClick={() => setSevFilter(active ? null : sev)}
                className="inline-flex cursor-pointer items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs font-medium transition-[filter,opacity,box-shadow] hover:brightness-110"
                style={{
                  background: `color-mix(in oklch, ${color} 14%, transparent)`,
                  borderColor: `color-mix(in oklch, ${color} 45%, transparent)`,
                  color,
                  opacity: sevFilter && !active ? 0.55 : 1,
                  boxShadow: active
                    ? `0 0 0 2px var(--background), 0 0 0 4px ${color}`
                    : undefined,
                }}
              >
                <span className="size-1.5 shrink-0 rounded-full" style={{ background: color }} />
                {label}
                <span className="font-mono text-[13px] font-semibold tabular-nums">{value}</span>
              </button>
            );
          })}
        </div>
      ) : null}

      <div className="mt-3 max-h-[60vh] overflow-auto rounded-lg border">
        <Table>
          <TableHeader className="[&_th]:sticky [&_th]:top-0 [&_th]:z-10 [&_th]:bg-card">
            <TableRow>
              <TableHead>{t("vuln.image")}</TableHead>
              <TableHead>{t("vuln.used.by")}</TableHead>
              <TableHead className="text-right">{t("vuln.critical")}</TableHead>
              <TableHead className="text-right">{t("vuln.high")}</TableHead>
              <TableHead className="text-right">{t("vuln.medium")}</TableHead>
              <TableHead className="text-right">{t("vuln.low")}</TableHead>
              <TableHead className="text-right">{t("vuln.total")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {resultsQuery.isPending ? (
              <TableRow>
                <TableCell colSpan={7} className="text-muted-foreground">
                  {t("vuln.loading.vulnerability.scan.results")}
                </TableCell>
              </TableRow>
            ) : resultsQuery.isError ? (
              <TableRow>
                <TableCell colSpan={7} className="text-muted-foreground">
                  {errText(resultsQuery.error, t("vuln.failed.to.load.vulnerability.scan.results"))}
                </TableCell>
              </TableRow>
            ) : !result?.scanned ? (
              <TableRow>
                <TableCell colSpan={7} className="text-muted-foreground">
                  {t("vuln.no.scan.results.yet.click.scan")}
                </TableCell>
              </TableRow>
            ) : !(result.items || []).some(
                (item) =>
                  !sevFilter ||
                  (item.counts?.[sevFilter.toLowerCase()] ?? 0) > 0,
              ) ? (
              <TableRow>
                <TableCell colSpan={7} className="text-muted-foreground">
                  {sevFilter
                    ? t("vuln.no.images.match.filter")
                    : t("vuln.no.container.images.found.in.this")}
                </TableCell>
              </TableRow>
            ) : (
              result.items!.map((item, idx) => {
                if (sevFilter && (item.counts?.[sevFilter.toLowerCase()] ?? 0) === 0) {
                  return null;
                }
                const entries = usageEntries(item.usages);
                const usagesTitle = (item.usages || [])
                  .map((u) => `${u.namespace || ""}/${u.pod || ""} (${u.container || ""})`)
                  .join(", ");
                const digest =
                  item.imageId && item.imageId.includes("@") ? item.imageId.split("@").pop() : "";
                const counts = item.counts || {};
                return (
                  <TableRow
                    key={idx}
                    className="cursor-pointer"
                    title={usagesTitle}
                    onClick={() => {
                      setModalImageIdx(idx);
                      setModalVuln(null);
                    }}
                  >
                    <TableCell>
                      <strong>{item.image || item.ref || "—"}</strong>
                      {digest ? (
                        <>
                          <br />
                          <code className="text-xs text-muted-foreground">{digest.slice(0, 19)}…</code>
                        </>
                      ) : null}
                      {item.error ? (
                        <>
                          <br />
                          <span className="text-xs" style={{ color: "var(--danger)" }}>
                            {t("vuln.scan.failed.message", { message: item.error })}
                          </span>
                        </>
                      ) : null}
                    </TableCell>
                    <TableCell className="text-sm text-muted-foreground">
                      {entries.length === 0 ? (
                        "—"
                      ) : (
                        entries.map((entry, i) => (
                          <span key={entry.key}>
                            {i > 0 ? ", " : null}
                            {onOpenResource ? (
                              <button
                                type="button"
                                className="cursor-pointer text-primary hover:underline"
                                title={`${entry.usage.pod || entry.usage.workload || ""} (${entry.usage.container || ""})`}
                                onClick={(e) => {
                                  e.stopPropagation();
                                  onOpenResource(entry.usage);
                                }}
                              >
                                {entry.label}
                              </button>
                            ) : (
                              entry.label
                            )}
                          </span>
                        ))
                      )}
                    </TableCell>
                    <TableCell className="text-right">{item.error ? "—" : countCell(counts.critical || 0)}</TableCell>
                    <TableCell className="text-right">{item.error ? "—" : countCell(counts.high || 0)}</TableCell>
                    <TableCell className="text-right">{item.error ? "—" : countCell(counts.medium || 0)}</TableCell>
                    <TableCell className="text-right">{item.error ? "—" : countCell(counts.low || 0)}</TableCell>
                    <TableCell className="text-right">{item.error ? "—" : countCell(counts.total || 0)}</TableCell>
                  </TableRow>
                );
              })
            )}
          </TableBody>
        </Table>
      </div>

      <Dialog
        open={modalImageIdx !== null && !!modalImage}
        onOpenChange={(next) => {
          if (!next) {
            setModalImageIdx(null);
            setModalVuln(null);
          }
        }}
      >
        <DialogContent className="max-h-[90vh] max-w-4xl overflow-y-auto sm:max-w-4xl">
          <DialogHeader>
            <DialogTitle>
              {modalVuln
                ? modalVuln.id || t("vuln.vulnerability.details")
                : modalImage?.image || modalImage?.ref || t("vuln.image.vulnerabilities.2")}
            </DialogTitle>
          </DialogHeader>
          {modalImage ? (
            modalVuln ? (
              <VulnDetail vuln={modalVuln} onBack={() => setModalVuln(null)} />
            ) : (
              <ImageList
                item={modalImage}
                onOpenVuln={setModalVuln}
                onOpenResource={onOpenResource}
              />
            )
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  );
}

function ImageList({
  item,
  onOpenVuln,
  onOpenResource,
}: {
  item: VulnImage;
  onOpenVuln: (v: VulnFinding) => void;
  onOpenResource?: (target: { namespace?: string; pod?: string; workload?: string }) => void;
}) {
  const { t } = useT();
  const usages = usageEntries(item.usages);
  const counts = item.counts || {};
  const vulns = item.vulnerabilities || [];
  const vulnSort = useTableSort<"severity" | "id" | "package" | "installed" | "fixed">(
    "severity",
    "desc",
  );
  const sortedVulns = sortRows(vulns, vulnSort.sortDir, (v) => {
    switch (vulnSort.sortKey) {
      case "id":
        return v.id ?? "";
      case "package":
        return v.pkgName ?? "";
      case "installed":
        return v.installedVersion ?? "";
      case "fixed":
        return v.fixedVersion ?? "";
      default:
        return v.severity ?? "";
    }
  });

  return (
    <div>
      <div className="mb-3 text-sm text-muted-foreground">
        <div>
          <strong>{t("vuln.image")}:</strong> <code>{item.image || "—"}</code>
        </div>
        {item.imageId ? (
          <div className="break-all">
            <strong>{t("vuln.image.id")}:</strong> <code>{item.imageId}</code>
          </div>
        ) : null}
        <div>
          <strong>{t("vuln.used.by.2")}:</strong>
          <br />
          {usages.length
            ? usages.map((entry) => {
                const label = `${entry.label} · ${entry.usage.pod || ""} (${entry.usage.container || ""})`;
                return (
                  <div key={entry.key}>
                    {onOpenResource ? (
                      <button
                        type="button"
                        className="cursor-pointer text-left text-primary hover:underline"
                        onClick={() => onOpenResource(entry.usage)}
                      >
                        {label}
                      </button>
                    ) : (
                      label
                    )}
                  </div>
                );
              })
            : "—"}
        </div>
      </div>
      {item.error ? (
        <p className="text-sm" style={{ color: "var(--danger)" }}>
          {t("vuln.scan.failed.message", { message: item.error })}
        </p>
      ) : !vulns.length ? (
        <p className="flex items-center gap-1.5 text-sm">
          <CircleCheck className="size-4 shrink-0 text-[var(--success)]" />
          {t("vuln.no.vulnerabilities.found.in.this.image")}
        </p>
      ) : (
        <>
          <p className="mb-2.5 text-sm text-muted-foreground">
            {t("vuln.vulnerabilities.critical.high.medium.low.unknown.total.critical", {
              total: counts.total || 0,
              critical: counts.critical || 0,
              high: counts.high || 0,
              medium: counts.medium || 0,
              low: counts.low || 0,
              unknown: counts.unknown || 0,
            })}
          </p>
          <div className="max-h-[55vh] overflow-auto rounded-lg border">
            <Table>
              <TableHeader className="[&_th]:sticky [&_th]:top-0 [&_th]:z-10 [&_th]:bg-card">
                <TableRow>
                  <TableHead><SortHeader label={t("vuln.severity")} sortKey="severity" activeKey={vulnSort.sortKey} dir={vulnSort.sortDir} onSort={vulnSort.toggleSort} /></TableHead>
                  <TableHead><SortHeader label={t("vuln.vulnerability")} sortKey="id" activeKey={vulnSort.sortKey} dir={vulnSort.sortDir} onSort={vulnSort.toggleSort} /></TableHead>
                  <TableHead><SortHeader label={t("vuln.package")} sortKey="package" activeKey={vulnSort.sortKey} dir={vulnSort.sortDir} onSort={vulnSort.toggleSort} /></TableHead>
                  <TableHead><SortHeader label={t("vuln.installed")} sortKey="installed" activeKey={vulnSort.sortKey} dir={vulnSort.sortDir} onSort={vulnSort.toggleSort} /></TableHead>
                  <TableHead><SortHeader label={t("vuln.fixed.in")} sortKey="fixed" activeKey={vulnSort.sortKey} dir={vulnSort.sortDir} onSort={vulnSort.toggleSort} /></TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {sortedVulns.map((v, idx) => (
                  <TableRow key={idx}>
                    <TableCell>
                      <SevBadge severity={v.severity} />
                    </TableCell>
                    <TableCell>
                      <Button
                        variant="outline"
                        size="sm"
                        className="font-mono"
                        onClick={() => onOpenVuln(v)}
                      >
                        {v.id || "—"}
                      </Button>
                    </TableCell>
                    <TableCell>
                      {v.pkgName || "—"}
                      {v.pkgPath ? (
                        <>
                          <br />
                          <span className="text-xs text-muted-foreground">{v.pkgPath}</span>
                        </>
                      ) : null}
                    </TableCell>
                    <TableCell className="text-muted-foreground">{v.installedVersion || "—"}</TableCell>
                    <TableCell className="text-muted-foreground">{v.fixedVersion || "—"}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        </>
      )}
    </div>
  );
}

function VulnDetail({ vuln, onBack }: { vuln: VulnFinding; onBack: () => void }) {
  const { t } = useT();
  const cvss = vuln.cvssScore
    ? `${t("vuln.cvss.score.source", { score: String(vuln.cvssScore), source: vuln.cvssSource || "" })}${vuln.cvssVector ? ` · ${vuln.cvssVector}` : ""}`
    : "";
  const refs = [vuln.primaryLink, ...(vuln.references || [])].filter(Boolean) as string[];
  const cveUrl = /^CVE-\d{4}-\d+$/i.test(vuln.id ?? "")
    ? `https://www.cve.org/CVERecord?id=${(vuln.id ?? "").toUpperCase()}`
    : "";

  return (
    <div>
      <Button variant="outline" size="sm" className="mb-3.5 gap-1" onClick={onBack}>
        <ArrowLeft className="h-3.5 w-3.5" />
        {t("vuln.back.to.vulnerabilities")}
      </Button>
      <div className="mb-3 flex flex-wrap items-center gap-2.5">
        {cveUrl ? (
          <a
            href={cveUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="text-base font-bold text-primary hover:underline"
            title={cveUrl}
          >
            {vuln.id}
          </a>
        ) : (
          <strong className="text-base">{vuln.id || "—"}</strong>
        )}
        <SevBadge severity={vuln.severity} />
      </div>
      <FieldRow label={t("vuln.title")}>{vuln.title || "—"}</FieldRow>
      <FieldRow label={t("vuln.description")}>
        <span className="whitespace-pre-wrap">{vuln.description || "—"}</span>
      </FieldRow>
      <FieldRow label={t("vuln.package")}>
        {vuln.pkgName || "—"}
        {vuln.pkgPath ? (
          <>
            <br />
            <span className="text-xs text-muted-foreground">{vuln.pkgPath}</span>
          </>
        ) : null}
        {vuln.target ? (
          <>
            <br />
            <span className="text-xs text-muted-foreground">{vuln.target}</span>
          </>
        ) : null}
      </FieldRow>
      <FieldRow label={t("vuln.installed.version")}>{vuln.installedVersion || "—"}</FieldRow>
      <FieldRow label={t("vuln.fixed.in")}>{vuln.fixedVersion || t("vuln.no.fix.available")}</FieldRow>
      {cvss ? <FieldRow label={t("vuln.cvss")}>{cvss}</FieldRow> : null}
      <FieldRow label={t("vuln.published")}>{vuln.publishedDate || "—"}</FieldRow>
      <FieldRow label={t("vuln.last.modified")}>{vuln.lastModifiedDate || "—"}</FieldRow>
      {vuln.primaryLink ? (
        <FieldRow label={t("vuln.primary.link")}>
          <a
            href={vuln.primaryLink}
            target="_blank"
            rel="noopener noreferrer"
            className="break-all text-primary hover:underline"
          >
            {vuln.primaryLink}
          </a>
        </FieldRow>
      ) : null}
      {refs.length ? (
        <FieldRow label={t("vuln.references")}>
          {refs.map((u) => (
            <div key={u}>
              <a
                href={u}
                target="_blank"
                rel="noopener noreferrer"
                className="break-all text-primary hover:underline"
              >
                {u}
              </a>
            </div>
          ))}
        </FieldRow>
      ) : null}
    </div>
  );
}
