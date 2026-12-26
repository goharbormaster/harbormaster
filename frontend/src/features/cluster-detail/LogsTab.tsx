import { useEffect, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Download } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { LogLines } from "@/components/LogLines";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import type { ClusterJobStatus } from "@/lib/cluster";

interface AppJobRecord {
  id: string;
  appId?: string;
  appName?: string;
  action?: string;
  startedAt?: string;
  state?: string;
  logs?: string[];
}

/** Short label for a job log tab: action + start time (or ID prefix). */
function opLabel(action?: string, startedAt?: string, id?: string): string {
  const when = startedAt ? new Date(startedAt).toLocaleTimeString() : (id ?? "").slice(0, 8);
  return `${action || "job"} · ${when}`;
}

function LogsPane({ refLabel, logs, title }: { refLabel: string; logs: string; title?: string }) {
  const { t } = useT();
  const download = () => {
    if (!logs.trim()) {
      toast.warning("No logs available to download yet");
      return;
    }
    const stamp = new Date().toISOString().replace(/[:.]/g, "-").slice(0, 19);
    const url = URL.createObjectURL(new Blob([logs], { type: "text/plain;charset=utf-8" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = `${refLabel}-execution-${stamp}.log`;
    a.click();
    URL.revokeObjectURL(url);
  };
  return (
    <Card>
      <CardHeader className="flex flex-row items-center justify-between">
        <CardTitle>{title ?? t("cluster.logs")}</CardTitle>
        <Button variant="outline" size="sm" className="gap-1.5" onClick={download}>
          <Download className="h-3.5 w-3.5" />
          {t("common.download.log")}
        </Button>
      </CardHeader>
      <CardContent>
        <LogLines text={logs} className="max-h-[50vh]" emptyText="Waiting for logs..." />
      </CardContent>
    </Card>
  );
}

/**
 * Logs tab: cluster operations vs per-app log tabs. One tab per job (from
 * history plus the live job), never closed automatically - only the user
 * closes them. Self-contained: owns the tab state and the job-history
 * query, and polls it while mounted.
 */
export function LogsTab({
  clusterName,
  refLabel,
  jobStatus,
  running,
  jobIsAppJob,
}: {
  clusterName: string;
  refLabel: string;
  jobStatus?: ClusterJobStatus;
  running: boolean;
  jobIsAppJob: boolean;
}) {
  const { t } = useT();
  const [logsScope, setLogsScope] = useState<"operations" | "apps">("operations");
  const [activeAppLog, setActiveAppLog] = useState<string | null>(null);
  // Open app log tabs accumulate over the session; only the user closes
  // them (a finished job never removes its tab).
  const [openAppLogs, setOpenAppLogs] = useState<
    Map<string, { label: string; logs: string; live?: boolean; state?: string }>
  >(new Map());
  // Cluster-operation log tabs (per job, same lifetime rule as app tabs).
  const [openOpLogs, setOpenOpLogs] = useState<
    Map<string, { label: string; logs: string; live?: boolean; state?: string }>
  >(new Map());
  const [activeOpLog, setActiveOpLog] = useState<string | null>(null);

  // App log tabs: recent app jobs from history plus the live app job.
  const appJobsQuery = useQuery<{ jobs: AppJobRecord[] }>({
    queryKey: ["jobs", "logs", refLabel],
    queryFn: () =>
      api.get<{ jobs: AppJobRecord[] }>(
        `/api/jobs?cluster=${encodeURIComponent(refLabel)}&limit=30`,
      ),
    refetchInterval: 5000,
  });

  // Merge new app activity into the open tabs: history fills a tab once,
  // the live job keeps updating its own tab. Entries are never removed here.
  useEffect(() => {
    const history = appJobsQuery.data?.jobs ?? [];
    if (history.length === 0 && !jobIsAppJob) return;
    setOpenAppLogs((prev) => {
      const next = new Map(prev);
      // Newest first: the first record per app is the latest one.
      const seen = new Set<string>();
      for (const j of history) {
        const label = j.appName || j.appId || "";
        if (!label || seen.has(label)) continue;
        seen.add(label);
        const cur = next.get(label);
        const logs = (j.logs ?? []).join("\n");
        if (!cur) {
          next.set(label, { label, logs, state: j.state });
        } else if (!cur.live && logs && logs !== cur.logs) {
          next.set(label, { label, logs, state: j.state });
        }
      }
      if (jobIsAppJob) {
        const label = jobStatus?.appId || "app";
        // Only this job's own logs: the shared appLogs sink accumulates
        // across apps and would show another app's output here.
        next.set(label, {
          label,
          logs: (jobStatus?.logs ?? []).join("\n"),
          live: running,
          state: jobStatus?.state,
        });
      }
      // A finished job stops being live, but its tab stays open.
      if (!running) {
        for (const [key, tab] of next) {
          if (tab.live) next.set(key, { ...tab, live: false });
        }
      }
      return next;
    });
  }, [appJobsQuery.data, jobIsAppJob, jobStatus, running]);

  // Cluster-operation log tabs: one per job ID, filled from history and
  // the live job, never removed automatically.
  useEffect(() => {
    const history = (appJobsQuery.data?.jobs ?? []).filter(
      (j) => !j.appId && j.action !== "install" && j.action !== "update",
    );
    const liveOp = jobStatus && !jobIsAppJob && jobStatus.id ? jobStatus : undefined;
    if (history.length === 0 && !liveOp) return;
    setOpenOpLogs((prev) => {
      const next = new Map(prev);
      for (const j of history) {
        if (!j.id) continue;
        const label = opLabel(j.action, j.startedAt, j.id);
        const logs = (j.logs ?? []).join("\n");
        const cur = next.get(j.id);
        if (!cur) {
          next.set(j.id, { label, logs, state: j.state });
        } else if (!cur.live && logs && logs !== cur.logs) {
          next.set(j.id, { label, logs, state: j.state });
        }
      }
      if (liveOp?.id) {
        next.set(liveOp.id, {
          label: opLabel(liveOp.action, undefined, liveOp.id),
          logs: (liveOp.logs ?? []).join("\n"),
          live: running,
          state: liveOp.state,
        });
      }
      if (!running) {
        for (const [key, tab] of next) {
          if (tab.live) next.set(key, { ...tab, live: false });
        }
      }
      return next;
    });
  }, [appJobsQuery.data, jobIsAppJob, jobStatus, running]);

  const appLogTabs = useMemo(
    () =>
      [...openAppLogs.values()].sort(
        (a, b) => Number(!!b.live) - Number(!!a.live) || a.label.localeCompare(b.label),
      ),
    [openAppLogs],
  );
  const activeAppTab = appLogTabs.find((tb) => tb.label === activeAppLog) ?? appLogTabs[0] ?? null;
  const opLogTabs = useMemo(
    () =>
      [...openOpLogs.entries()]
        .map(([id, tab]) => ({ id, ...tab }))
        .sort((a, b) => Number(!!b.live) - Number(!!a.live) || b.id.localeCompare(a.id)),
    [openOpLogs],
  );
  const activeOpTab = opLogTabs.find((tb) => tb.id === activeOpLog) ?? opLogTabs[0] ?? null;

  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap gap-2">
        <Button
          size="sm"
          variant={logsScope === "operations" ? "default" : "outline"}
          onClick={() => setLogsScope("operations")}
        >
          {t("logs.cluster.operations")}
        </Button>
        <Button
          size="sm"
          variant={logsScope === "apps" ? "default" : "outline"}
          onClick={() => setLogsScope("apps")}
        >
          {t("logs.apps")}
        </Button>
      </div>
      {logsScope === "operations" ? (
        <div className="grid gap-3">
          <div className="flex flex-wrap gap-1.5">
            {opLogTabs.map((tb) => (
              <span
                key={tb.id}
                className={`inline-flex items-center gap-1 rounded-md border px-2 py-1 text-xs ${activeOpTab?.id === tb.id ? "bg-accent font-semibold" : ""}`}
              >
                <button type="button" onClick={() => setActiveOpLog(tb.id)}>
                  {tb.label}
                  {tb.live ? <span className="ml-1 text-primary">●</span> : null}
                </button>
                <button
                  type="button"
                  aria-label={t("logs.close.tab")}
                  className="text-muted-foreground hover:text-foreground"
                  onClick={() =>
                    setOpenOpLogs((prev) => {
                      const next = new Map(prev);
                      next.delete(tb.id);
                      return next;
                    })
                  }
                >
                  ×
                </button>
              </span>
            ))}
            {opLogTabs.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t("logs.no.cluster.logs")}</p>
            ) : null}
          </div>
          {activeOpTab ? (
            <LogsPane
              refLabel={`${clusterName}-${activeOpTab.label}`}
              title={activeOpTab.label}
              logs={activeOpTab.logs}
            />
          ) : null}
        </div>
      ) : (
        <div className="grid gap-3">
          <div className="flex flex-wrap gap-1.5">
            {appLogTabs.map((tb) => (
              <span
                key={tb.label}
                className={`inline-flex items-center gap-1 rounded-md border px-2 py-1 text-xs ${activeAppTab?.label === tb.label ? "bg-accent font-semibold" : ""}`}
              >
                <button type="button" onClick={() => setActiveAppLog(tb.label)}>
                  {tb.label}
                  {tb.live ? <span className="ml-1 text-primary">●</span> : null}
                </button>
                <button
                  type="button"
                  aria-label={t("logs.close.tab")}
                  className="text-muted-foreground hover:text-foreground"
                  onClick={() =>
                    setOpenAppLogs((prev) => {
                      const next = new Map(prev);
                      next.delete(tb.label);
                      return next;
                    })
                  }
                >
                  ×
                </button>
              </span>
            ))}
            {appLogTabs.length === 0 ? (
              <p className="text-sm text-muted-foreground">{t("logs.no.app.logs")}</p>
            ) : null}
          </div>
          {activeAppTab ? (
            <LogsPane
              refLabel={`${clusterName}-${activeAppTab.label}`}
              title={activeAppTab.label}
              logs={activeAppTab.logs}
            />
          ) : null}
        </div>
      )}
    </div>
  );
}
