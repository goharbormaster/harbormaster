import { useEffect, useMemo, useState } from "react";
import {
  ChevronRight,
  Download,
  Play,
  Power,
  RotateCcw,
  Rocket,
  Eraser,
  Ban,
  Trash2,
} from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button, buttonVariants } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useT } from "@/i18n";
import { useLocalStorage } from "@/hooks/useLocalStorage";
import { api, ApiError } from "@/lib/api";
import {
  ACTION_STEPS,
  clusterRef,
  normalizeStatus,
  resolveClusterBadge,
  type ClusterJobStatus,
  type ClusterPower,
  type ClusterRecord,
} from "@/lib/cluster";
import { cn } from "@/lib/utils";
import { useAuth } from "@/auth/AuthProvider";
import { hasPermission, usePermission, PERMS } from "@/lib/perms";
import { ConfirmDialog, type ConfirmOptions } from "@/components/ConfirmDialog";
import { ResolvedStatusBadge } from "@/components/StatusBadge";
import { OverviewTab } from "@/features/inspector/OverviewTab";
import { NodesTab } from "@/features/inspector/NodesTab";
import { AppsTab, type LogSink } from "@/features/inspector/AppsTab";
import { StructureTab } from "@/features/structure/StructureTab";
import { UpdateTab } from "@/features/inspector/UpdateTab";
import { VulnsTab } from "@/features/inspector/VulnsTab";
import { ResourcesTab } from "@/features/inspector/ResourcesTab";
import { ClusterSettingsTab } from "@/features/inspector/ClusterSettingsTab";
import { ClusterBarrelmenTab } from "@/features/inspector/ClusterBarrelmenTab";
import { LogLines } from "@/components/LogLines";
import {
  INSPECTABLE_STATUSES,
  type InspectData,
} from "@/lib/inspect";
import { statusLabelKey } from "@/lib/cluster";
import { clusterProvision, webhookAuthEnabled } from "@/lib/clusterConfig";
import type { CatalogApp } from "@/lib/apps";

const REFRESH_STORAGE_KEY = "km_inspector_refresh_ms";
const REFRESH_OPTIONS = [
  { value: "0", labelKey: "settings.off" },
  { value: "5000", labelKey: "cluster.5s" },
  { value: "10000", labelKey: "cluster.10s" },
  { value: "30000", labelKey: "cluster.30s" },
  { value: "60000", labelKey: "cluster.1m" },
];

const INSPECTOR_TABS = [
  { id: "overview", labelKey: "cluster.overview.health" },
  { id: "nodes", labelKey: "cluster.nodes.compute" },
  { id: "apps", labelKey: "common.apps" },
  { id: "structure", labelKey: "structure.title" },
  { id: "update", labelKey: "update.update" },
  { id: "vulnerabilities", labelKey: "cluster.vulnerabilities" },
  { id: "resources", labelKey: "cluster.k8s.resources.crds" },
  { id: "settings", labelKey: "settings.settings" },
  { id: "barrelmen", labelKey: "barrelmen.title" },
  { id: "logs", labelKey: "cluster.logs" },
] as const;

type LifecycleEndpoint = "deploy" | "clean" | "start" | "stop" | "reboot";

interface LifecycleSpec {
  endpoint: LifecycleEndpoint;
  titleKey: string;
  messageKey: string;
  confirmKey: string;
  toastKey: string;
  variant: "primary" | "warn";
  icon: typeof Rocket;
  labelKey: string;
}

const LIFECYCLE: Record<LifecycleEndpoint, LifecycleSpec> = {
  deploy: {
    endpoint: "deploy",
    titleKey: "cluster.deploy.cluster",
    messageKey: "cluster.provision.vms.and.bootstrap.kubernetes.for.name",
    confirmKey: "cluster.start.deploy",
    toastKey: "cluster.deployment.started.for.name",
    variant: "primary",
    icon: Rocket,
    labelKey: "common.deploy",
  },
  clean: {
    endpoint: "clean",
    titleKey: "cluster.clean.kubernetes.cluster",
    messageKey: "cluster.reset.kubeadm.and.wipe.kubernetes.from.name",
    confirmKey: "cluster.clean.nodes",
    toastKey: "cluster.cleaning.kubernetes.on.name",
    variant: "warn",
    icon: Eraser,
    labelKey: "common.clean",
  },
  start: {
    endpoint: "start",
    titleKey: "cluster.start.cluster",
    messageKey: "cluster.power.on.all.stopped.vms.in.name",
    confirmKey: "cluster.start.cluster",
    toastKey: "cluster.starting.vms.for.name",
    variant: "primary",
    icon: Play,
    labelKey: "common.start",
  },
  stop: {
    endpoint: "stop",
    titleKey: "cluster.stop.cluster",
    messageKey: "cluster.power.off.all.vms.in.cluster.name",
    confirmKey: "cluster.stop.cluster",
    toastKey: "cluster.stopping.vms.for.name",
    variant: "warn",
    icon: Power,
    labelKey: "common.stop",
  },
  reboot: {
    endpoint: "reboot",
    titleKey: "cluster.reboot.cluster",
    messageKey: "cluster.reboot.all.vms.in.cluster.name",
    confirmKey: "cluster.reboot.cluster",
    toastKey: "cluster.rebooting.vms.for.name",
    variant: "warn",
    icon: RotateCcw,
    labelKey: "common.reboot",
  },
};

/**
 * Cluster detail chrome (legacy frontend/js/cluster/detail.js +
 * detail_actions.js parity): lifecycle actions with confirms,
 * config strip, progress bar + steps, auto-refresh combobox,
 * inspector tab bar. Tab bodies are separate components below;
 * the logs pane polls with /api/status here.
 */
export function ClusterDetail() {
  const { t } = useT();
  const { me } = useAuth();
  const canDeploy = usePermission(PERMS.clustersDeploy);
  const canPower = usePermission(PERMS.clustersPower);
  const canDeleteCluster = usePermission(PERMS.clustersDelete);
  const canKubeconfig = usePermission(PERMS.clustersKubeconfig);
  const canCancel = usePermission(PERMS.jobsCancel);
  const queryClient = useQueryClient();
  const ref = useMemo(
    () => new URLSearchParams(window.location.search).get("name") || "",
    [],
  );
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  // Deep link from domain/app tables: ?namespace=<ns> opens the resources
  // tab with that namespace selected.
  const initialNamespace = useMemo(
    () => new URLSearchParams(window.location.search).get("namespace") ?? undefined,
    [],
  );
  const [tab, setTab] = useState<string>(initialNamespace ? "resources" : "overview");
  // Logs tab: cluster operations vs per-app log tabs (dynamic, closable).
  const [logsScope, setLogsScope] = useState<"operations" | "apps">("operations");
  const [resourcesNamespace, setResourcesNamespace] = useState<string | undefined>(initialNamespace);
  const openNamespace = (ns: string) => {
    setResourcesNamespace(ns);
    setTab("resources");
  };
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
  // App-install live logs (legacy: detailLogs app-install mode +
  // localStorage hm_app_logs_<cluster> persistence).
  const [appLogs, setAppLogs] = useState<string>(() => {
    try {
      return localStorage.getItem(`hm_app_logs_${ref}`) || "";
    } catch {
      return "";
    }
  });
  const logSink = useMemo<LogSink>(
    () => ({
      set: (text: string) => {
        setAppLogs(text);
        try {
          localStorage.setItem(`hm_app_logs_${ref}`, text);
        } catch {
          /* ignore */
        }
      },
      append: (line: string) => {
        setAppLogs((prev) => {
          const ts = new Date().toTimeString().split(" ")[0];
          const next = `${prev}[${ts}] ${line}\n`;
          try {
            localStorage.setItem(`hm_app_logs_${ref}`, next);
          } catch {
            /* ignore */
          }
          return next;
        });
      },
      reset: () => {
        setAppLogs("");
        try {
          localStorage.removeItem(`hm_app_logs_${ref}`);
        } catch {
          /* ignore */
        }
      },
    }),
    [ref],
  );
  const [refreshMs, setRefreshMs] = useLocalStorage(REFRESH_STORAGE_KEY, "10000");

  const clustersQuery = useQuery<ClusterRecord[]>({
    queryKey: ["clusters"],
    queryFn: () => api.get<ClusterRecord[]>("/api/clusters"),
    refetchInterval: 2000,
  });
  const cluster = (clustersQuery.data ?? []).find(
    (c) => c.id === ref || c.name === ref,
  );
  const isExternal = cluster?.platform === "external";
  const isExisting = cluster?.platform === "existing";


  const statusQuery = useQuery<ClusterJobStatus>({
    queryKey: ["cluster-status", ref],
    queryFn: () =>
      api.get<ClusterJobStatus>(`/api/status?cluster=${encodeURIComponent(ref)}`),
    refetchInterval: 2000,
    enabled: !!cluster,
  });
  const jobStatus = statusQuery.data;

  const powerQuery = useQuery<ClusterPower>({
    queryKey: ["cluster-power", ref],
    queryFn: () =>
      api.get<ClusterPower>(`/api/clusters/${encodeURIComponent(ref)}/power`),
    refetchInterval: 5000,
    enabled: !!cluster && !isExternal && !isExisting,
  });
  const power = powerQuery.data;

  // Inspector data (overview/nodes tabs): fetched while the cluster
  // is inspectable; cadence follows the auto-refresh combobox.
  const inspectable = INSPECTABLE_STATUSES.has(
    normalizeStatus(cluster?.effectiveStatus || cluster?.status),
  );
  const refreshMsNum = Number(refreshMs) || 0;
  const inspectQuery = useQuery<InspectData>({
    queryKey: ["inspect", ref],
    queryFn: () =>
      api.get<InspectData>(`/api/clusters/${encodeURIComponent(ref)}/inspect`),
    enabled: !!cluster && inspectable,
    refetchInterval: refreshMsNum > 0 ? refreshMsNum : false,
    retry: false,
  });

  // Catalog apps (cached ["apps"] query) resolve the CRI/CNI app IDs
  // stored on the provision config to their display names.
  const appsQuery = useQuery<CatalogApp[]>({
    queryKey: ["apps"],
    queryFn: () => api.get<CatalogApp[]>("/api/apps"),
  });

  const running = !isExternal && jobStatus?.state === "running";
  // App-install jobs own the persistent app-log sink; any other
  // running job (deploy/destroy/...) must show its own live logs.
  const jobIsAppJob =
    !!jobStatus?.appId || jobStatus?.action === "install" || jobStatus?.action === "update";
  const isReady = cluster?.status === "ready";
  const displayStatus = cluster?.effectiveStatus || cluster?.status;
  const { label: badgeLabel, badgeStatus } = resolveClusterBadge(
    displayStatus,
    jobStatus,
    running,
  );

  useEffect(() => {
    if (cluster) document.title = `${cluster.name} — HarborMaster`;
  }, [cluster?.name]);

  // A non-app job starting (e.g. redeploy after a cancelled deploy)
  // invalidates any previously sunk app logs: they persist in
  // localStorage and used to shadow the new job's live logs in the
  // Logs tab forever. Clear the sink so the tab follows the job.
  useEffect(() => {
    if (running && !jobIsAppJob && appLogs) {
      logSink.reset();
    }
  }, [running, jobIsAppJob, jobStatus?.id, appLogs, logSink]);

  useEffect(() => {
  }, [refreshMs]);

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ["clusters"] });
    void queryClient.invalidateQueries({ queryKey: ["cluster-status", ref] });
  };

  const actionMutation = useMutation({
    mutationFn: async (vars: { endpoint: LifecycleEndpoint; force: boolean }) =>
      api.post(`/api/clusters/${encodeURIComponent(ref)}/${vars.endpoint}`, {
        force: vars.force,
      }),
    onSuccess: (_data, vars) => {
      toast.info(t(LIFECYCLE[vars.endpoint].toastKey, { name: cluster?.name ?? ref }));
      invalidate();
    },
    onError: (err) => {
      console.error("Cluster action failed:", err);
    },
  });

  const cancelMutation = useMutation({
    mutationFn: async () =>
      api.post(`/api/jobs/${encodeURIComponent(jobStatus?.id || "")}/cancel`, {}),
    onSuccess: () => {
      toast.warning(t("cluster.cancelling.active.job.for.name", { name: cluster?.name ?? ref }));
      invalidate();
    },
  });

  const webhookKubeconfigMutation = useMutation({
    mutationFn: async () =>
      api.post<{ kubeconfig?: string }>(
        `/api/clusters/${encodeURIComponent(ref)}/webhook-kubeconfig`,
        {},
      ),
    onSuccess: (resp) => {
      if (!resp.kubeconfig) return;
      const blob = new Blob([resp.kubeconfig], { type: "application/yaml" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `${cluster?.name || "cluster"}-webhook.yaml`;
      a.click();
      URL.revokeObjectURL(url);
      toast.success(t("cluster.webhook.kubeconfig.downloaded"));
    },
    onError: (err) =>
      toast.error(err instanceof ApiError ? err.body : t("cluster.webhook.kubeconfig")),
  });

  const destroyMutation = useMutation({
    mutationFn: async (vars?: { cleanNodes: boolean }) =>
      api.del(`/api/clusters/${encodeURIComponent(ref)}`, {
        cleanNodes: vars?.cleanNodes ?? false,
      }),
    onSuccess: () => {
      toast.warning(
        t("cluster.destroying.cluster.name", { name: cluster?.name ?? ref }),
      );
      window.location.href = "/";
    },
  });

  const askLifecycle = (endpoint: LifecycleEndpoint) => {
    const spec = LIFECYCLE[endpoint];
    const name = cluster?.name ?? ref;
    setConfirm({
      title: t(spec.titleKey),
      message: t(spec.messageKey, { name }),
      confirmText: t(spec.confirmKey),
      variant: spec.variant,
      onConfirm: async () => {
        setConfirm(null);
        await actionMutation.mutateAsync({ endpoint, force: false });
      },
      // Deploy confirm carries the force-recreate choice: when
      // checked, existing VMs are deleted and recreated instead of
      // reused (the backend's `force` deploy flag).
      ...(endpoint === "deploy"
        ? {
            checkboxLabel: t("common.force.recreate.existing.vms"),
            onConfirmChecked: async (force: boolean) => {
              setConfirm(null);
              await actionMutation.mutateAsync({ endpoint, force });
            },
          }
        : {}),
    });
  };

  const askDestroy = () => {
    const name = cluster?.name ?? ref;
    setConfirm({
      title: t("cluster.destroy.cluster"),
      message: t("cluster.destroy.all.vms.and.unregister.cluster.name", { name }),
      confirmText: t("cluster.destroy.cluster"),
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        await destroyMutation.mutateAsync({ cleanNodes: false });
      },
      // Optional node clean: kubeadm-reset every node over SSH before
      // the destroy proceeds (the job aborts if a node cannot be
      // cleaned). Matters most for existing-VM clusters, whose
      // machines survive the unregister.
      checkboxLabel: t("cluster.destroy.clean.nodes.first"),
      onConfirmChecked: async (cleanNodes: boolean) => {
        setConfirm(null);
        await destroyMutation.mutateAsync({ cleanNodes });
      },
    });
  };

  // App log tabs: recent app jobs from history plus the live app job.
  const appJobsQuery = useQuery<{ jobs: AppJobRecord[] }>({
    queryKey: ["jobs", "logs", ref],
    queryFn: () => api.get<{ jobs: AppJobRecord[] }>(`/api/jobs?cluster=${encodeURIComponent(ref)}&limit=30`),
    enabled: tab === "logs",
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
    () => [...openAppLogs.values()].sort((a, b) => Number(!!b.live) - Number(!!a.live) || a.label.localeCompare(b.label)),
    [openAppLogs],
  );
  const activeAppTab =
    appLogTabs.find((tb) => tb.label === activeAppLog) ?? appLogTabs[0] ?? null;
  const opLogTabs = useMemo(
    () =>
      [...openOpLogs.entries()]
        .map(([id, tab]) => ({ id, ...tab }))
        .sort((a, b) => Number(!!b.live) - Number(!!a.live) || b.id.localeCompare(a.id)),
    [openOpLogs],
  );
  const activeOpTab = opLogTabs.find((tb) => tb.id === activeOpLog) ?? opLogTabs[0] ?? null;

  if (!ref) {
    return (
      <Main>
        <p className="text-sm text-muted-foreground">
          {"Missing cluster name in URL"}
        </p>
      </Main>
    );
  }

  if (clustersQuery.isPending) {
    return (
      <Main>
        <p className="text-sm text-muted-foreground">…</p>
      </Main>
    );
  }

  if (!cluster) {
    return (
      <Main>
        <Card className="mx-auto max-w-md text-center">
          <CardHeader>
            <CardTitle>404</CardTitle>
          </CardHeader>
          <CardContent className="grid gap-3">
            <p className="text-sm text-muted-foreground">
              {t("common.the.requested.resource.or.page.does")}
            </p>
            <a href="/?view=cluster" className={buttonVariants({ variant: "outline" })}>
              {t("ui.cluster.list")}
            </a>
          </CardContent>
        </Card>
      </Main>
    );
  }

  // API emits lowercase "provision" (model json tag); the accessor
  // reads both casings.
  const prov = clusterProvision(cluster.config);
  const appNameById = (id: string) =>
    (appsQuery.data ?? []).find((a) => a.id === id)?.name;
  const criId: string = prov.CRI || "containerd";
  const criValue = isExternal ? "—" : appNameById(criId) || criId;
  const cniId: string = prov.CNI || "flannel";
  const cniValue = isExternal
    ? "—"
    : cniId === "custom"
      ? t("common.custom.manifest.url.yaml")
      : appNameById(cniId) || cniId;
  const csiId: string = prov.CSI || "";
  const csiValue = isExternal
    ? "—"
    : csiId
      ? appNameById(csiId) || csiId
      : t("common.csi.none");
  const action = normalizeStatus(jobStatus?.action);
  const state = normalizeStatus(jobStatus?.state) || "idle";
  const isCompleted = state === "completed";
  const progressVisible =
    action !== "install" &&
    action !== "update" &&
    action !== "k8s-upgrade" &&
    action !== "vuln-scan" &&
    (running || state === "failed" || state === "cancelled");
  const pct = Math.min(
    100,
    Math.max(0, Number(jobStatus?.progress ?? (isCompleted ? 100 : 0)) || 0),
  );
  const steps = ACTION_STEPS[action] || ACTION_STEPS.deploy;
  let activeIdx = -1;
  if (running && !isCompleted) {
    for (let i = steps.length - 1; i >= 0; i--) {
      if (pct >= steps[i].threshold) {
        activeIdx = i;
        break;
      }
    }
  }

  const jobRunning = running;
  const startDisabled = jobRunning || !power || power.total === 0 || power.stopped === 0;
  const stopDisabled = jobRunning || !power || power.total === 0 || power.running === 0;
  const rebootDisabled = stopDisabled;


  // Tab visibility follows the read permission backing each tab's
  // data (overview/nodes ride on the page-level clusters:read gate).
  const TAB_PERMS: Record<string, string> = {
    apps: PERMS.appsRead,
    structure: PERMS.appsRead,
    update: PERMS.appsRead,
    vulnerabilities: PERMS.resourcesRead,
    resources: PERMS.resourcesRead,
    barrelmen: PERMS.barrelmenClusterRead,
    logs: PERMS.resourcesRead,
  };
  const visibleTabs = INSPECTOR_TABS.filter(
    (tabDef) =>
      !(isExternal && tabDef.id === "settings") &&
      (!TAB_PERMS[tabDef.id] || hasPermission(me, TAB_PERMS[tabDef.id])),
  );

  return (
    <Main>
      {/* Breadcrumb + title */}
      <div className="mb-1 flex items-center gap-1 text-sm text-muted-foreground">
        <a href="/?view=cluster" className="hover:text-foreground">
          {t("ui.cluster.list")}
        </a>
        <ChevronRight className="h-3.5 w-3.5" />
        <span className="text-foreground">{cluster.name}</span>
      </div>
      <div className="mb-4 flex flex-wrap items-center gap-3">
        <h1 className="text-xl font-semibold">{`Cluster: ${cluster.name}`}</h1>
        {cluster.id ? (
          <span className="font-mono text-xs text-muted-foreground" title={cluster.id}>
            ID {cluster.id.slice(0, 8)}
          </span>
        ) : null}
        {inspectQuery.data?.serverVersion ? (
          <span className="rounded-full bg-muted px-2 py-0.5 text-xs font-medium">
            {inspectQuery.data.serverVersion}
          </span>
        ) : null}
        <ResolvedStatusBadge label={badgeLabel} badgeStatus={badgeStatus} />
      </div>

      {/* Lifecycle actions */}
      {!isExternal ? (
        <div className="mb-4 flex flex-wrap gap-2">
          {canDeploy ? (
            <LifecycleButton
              spec={LIFECYCLE.deploy}
              disabled={running || isReady}
              title={
                isReady
                  ? "Cluster is already deployed (run Clean Cluster first to re-deploy)"
                  : undefined
              }
              onClick={() => askLifecycle("deploy")}
            />
          ) : null}
          {canDeploy ? (
            <LifecycleButton
              spec={LIFECYCLE.clean}
              disabled={running || !(cluster.nodes && cluster.nodes.length > 0)}
              onClick={() => askLifecycle("clean")}
            />
          ) : null}
          {canPower && !isExisting ? (
            <LifecycleButton
              spec={LIFECYCLE.start}
              disabled={startDisabled}
              title={
                power && power.stopped > 0
                  ? `Power on ${power.stopped} stopped VM(s)`
                  : "All cluster VMs are already running"
              }
              onClick={() => askLifecycle("start")}
            />
          ) : null}
          {canPower && !isExisting ? (
            <LifecycleButton
              spec={LIFECYCLE.stop}
              disabled={stopDisabled}
              title={
                power && power.running > 0
                  ? `Power off ${power.running} running VM(s)`
                  : "All cluster VMs are already powered off"
              }
              onClick={() => askLifecycle("stop")}
            />
          ) : null}
          {canPower && !isExisting ? (
            <LifecycleButton
              spec={LIFECYCLE.reboot}
              disabled={rebootDisabled}
              title={
                power && power.running > 0
                  ? `Reboot ${power.running} running VM(s)`
                  : "No running VMs to reboot"
              }
              onClick={() => askLifecycle("reboot")}
            />
          ) : null}
          {canDeleteCluster ? (
            <Button
              variant="outline"
              disabled={running}
              className="gap-1.5 border-destructive/50 capitalize text-destructive hover:bg-destructive/10"
              onClick={askDestroy}
            >
              <Trash2 className="h-4 w-4" />
              {t("common.destroy")}
            </Button>
          ) : null}
          {canCancel ? (
            <Button
              variant="destructive"
              disabled={!running}
              className="gap-1.5"
              onClick={() => void cancelMutation.mutateAsync()}
            >
              <Ban className="h-4 w-4" />
              {t("settings.cancel")}
            </Button>
          ) : null}
          {canKubeconfig && cluster.kubeconfig ? (
            <Button
              variant="secondary"
              className="gap-1.5"
              onClick={() => {
                window.location.href = `/api/kubeconfig/${encodeURIComponent(clusterRef(cluster))}`;
              }}
            >
              <Download className="h-4 w-4" />
              Kubeconfig
            </Button>
          ) : null}
          {canKubeconfig && webhookAuthEnabled(cluster.config) ? (
            <Button
              variant="secondary"
              className="gap-1.5"
              disabled={webhookKubeconfigMutation.isPending}
              onClick={() => webhookKubeconfigMutation.mutate()}
            >
              <Download className="h-4 w-4" />
              {t("cluster.webhook.kubeconfig")}
            </Button>
          ) : null}
        </div>
      ) : null}

      {/* Config strip */}
      <div className="mb-4 grid grid-cols-1 gap-3 sm:grid-cols-3">
        <ConfigTile label={t("common.control.vip")}>
          {isExternal ? "External API" : prov.ControlVIP || "—"}
        </ConfigTile>
        <ConfigTile label={t("cluster.kubernetes.version")}>
          {inspectQuery.data?.serverVersion || prov.KubernetesVersion || "—"}
        </ConfigTile>
        <ConfigTile label={t("cluster.platform.pod.cidr")}>
          {isExternal
            ? "external • imported kubeconfig"
            : `${cluster.platform} • ${prov.PodCIDR || "10.244.0.0/16"}`}
        </ConfigTile>
      </div>

      {/* Runtime strip */}
      <div className="mb-4 grid grid-cols-1 gap-3 sm:grid-cols-3">
        <ConfigTile label={t("common.cri.container.runtime")}>{criValue}</ConfigTile>
        <ConfigTile label={t("common.cni.network.plugin")}>{cniValue}</ConfigTile>
        <ConfigTile label={t("common.csi.storage.driver")}>{csiValue}</ConfigTile>
      </div>

      {/* Progress */}
      {progressVisible ? (
        <Card className="mb-4">
          <CardContent className="pt-4">
            <div className="mb-2 flex items-center justify-between gap-3">
              <span className="text-sm font-medium">
                {jobStatus?.stage
                  ? t(jobStatus.stage)
                  : state === "idle"
                    ? t("common.idle")
                    : state}
              </span>
              <span className="font-mono text-sm">{pct}%</span>
            </div>
            <Progress
              value={pct}
              className="mb-3"
              tone={
                isCompleted
                  ? "success"
                  : state === "failed" || state === "cancelled"
                    ? "error"
                    : "default"
              }
            />
            <ol className="flex flex-wrap gap-x-4 gap-y-1">
              {steps.map((step, idx) => {
                const done = isCompleted || (activeIdx !== -1 && idx < activeIdx);
                const active = idx === activeIdx;
                return (
                  <li
                    key={step.label}
                    className={cn(
                      "text-xs",
                      done && "text-[var(--success)]",
                      active && "font-semibold text-primary",
                      !done && !active && "text-muted-foreground",
                    )}
                  >
                    {t(step.label)}
                  </li>
                );
              })}
            </ol>
          </CardContent>
        </Card>
      ) : null}

      {/* Auto-refresh */}
      <div className="mb-2 flex items-center justify-end gap-2">
        <label className="text-xs font-semibold whitespace-nowrap" htmlFor="inspector-refresh">
          {t("cluster.auto.refresh")}
        </label>
        <Select
          value={refreshMs}
          items={REFRESH_OPTIONS.map((opt) => ({ value: opt.value, label: t(opt.labelKey) }))}
          onValueChange={(value) => {
            if (value) setRefreshMs(value);
          }}
        >
          <SelectTrigger id="inspector-refresh" className="w-28">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {REFRESH_OPTIONS.map((opt) => (
              <SelectItem key={opt.value} value={opt.value}>
                {t(opt.labelKey)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {/* Inspector tab bar */}
      <div role="tablist" className="flex flex-wrap gap-1 border-b">
        {visibleTabs.map((tabDef) => (
          <Button
            key={tabDef.id}
            role="tab"
            aria-selected={tab === tabDef.id}
            variant="ghost"
            size="sm"
            className={cn(
              "rounded-b-none",
              tab === tabDef.id &&
                "bg-accent text-accent-foreground shadow-[inset_0_-2px_0_var(--primary)]",
            )}
            onClick={() => setTab(tabDef.id)}
          >
            {t(tabDef.labelKey)}
          </Button>
        ))}
      </div>
      <div key={tab} className="hm-view-enter pt-4">
        {tab === "logs" ? (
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
                    refLabel={`${cluster.name}-${activeOpTab.label}`}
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
                    refLabel={`${cluster.name}-${activeAppTab.label}`}
                    title={activeAppTab.label}
                    logs={activeAppTab.logs}
                  />
                ) : null}
              </div>
            )}
          </div>
        ) : tab === "apps" ? (
          <AppsTab
            refLabel={ref}
            inspectable={inspectable}
            clusterStatus={displayStatus}
            logSink={logSink}
            onOpenNamespace={openNamespace}
          />
        ) : tab === "overview" || tab === "nodes" ? (
          inspectable && inspectQuery.isError ? (
            <Card>
              <CardContent className="py-6 text-center text-sm text-muted-foreground">
                {inspectQuery.error instanceof Error
                  ? inspectQuery.error.message
                  : "Cluster not deployed yet"}
              </CardContent>
            </Card>
          ) : inspectable ? (
            tab === "overview" ? (
              <OverviewTab data={inspectQuery.data} refLabel={ref} onOpenNamespace={openNamespace} />
            ) : (
              <NodesTab
                refLabel={ref}
                data={inspectQuery.data}
                cluster={cluster}
                onRefresh={() => void inspectQuery.refetch()}
              />
            )
          ) : (
            <Card>
              <CardContent className="py-6 text-center text-sm text-muted-foreground">
                {t("cluster.cluster.is.inspection.unavailable.status", {
                  status: t(statusLabelKey(displayStatus) || displayStatus || ""),
                })}
              </CardContent>
            </Card>
          )
        ) : tab === "structure" ? (
          <StructureTab refLabel={ref} refreshMs={refreshMsNum} />
        ) : tab === "update" ? (
          <UpdateTab refLabel={ref} onOpenNamespace={openNamespace} />
        ) : tab === "vulnerabilities" ? (
          <VulnsTab refLabel={ref} />
        ) : tab === "resources" ? (
          <ResourcesTab
            refLabel={ref}
            inspectData={inspectQuery.data}
            inspectable={inspectable}
            clusterStatus={displayStatus}
            initialNamespace={resourcesNamespace}
          />
        ) : tab === "settings" ? (
          <ClusterSettingsTab
            refLabel={ref}
            cluster={cluster}
            onApplied={invalidate}
          />
        ) : tab === "barrelmen" ? (
          <ClusterBarrelmenTab refLabel={ref} cluster={cluster} />
        ) : null}
      </div>

      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </Main>
  );
}

function Main({ children }: { children: React.ReactNode }) {
  return <main className="mx-auto w-full max-w-[1600px] px-4 py-6">{children}</main>;
}

function ConfigTile({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="rounded-lg border bg-card px-3 py-2">
      <div className="text-xs text-muted-foreground">{label}</div>
      <div className="truncate font-mono text-sm font-medium">{children}</div>
    </div>
  );
}

function LifecycleButton({
  spec,
  disabled,
  title,
  onClick,
}: {
  spec: LifecycleSpec;
  disabled?: boolean;
  title?: string;
  onClick: () => void;
}) {
  const { t } = useT();
  const Icon = spec.icon;
  return (
    <Button
      variant={spec.variant === "warn" ? "outline" : "default"}
      disabled={disabled}
      title={title}
      className={cn(
        "gap-1.5 capitalize",
        spec.variant === "warn" &&
          "border-[var(--warn)]/50 text-[var(--warn)] hover:bg-[var(--warn)]/10",
      )}
      onClick={onClick}
    >
      <Icon className="h-4 w-4" />
      {t(spec.labelKey)}
    </Button>
  );
}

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
