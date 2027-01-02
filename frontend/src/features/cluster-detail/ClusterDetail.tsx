import { useEffect, useMemo, useState } from "react";
import { X } from "lucide-react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button, buttonVariants } from "@/components/ui/button";
import { Progress } from "@/components/ui/progress";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { useT } from "@/i18n";
import { useLocalStorage } from "@/hooks/useLocalStorage";
import { api, ApiError } from "@/lib/api";
import { errText } from "@/lib/errors";
import {
  clusterRef,
} from "@/lib/cluster";
import { cn } from "@/lib/utils";
import { useAuth } from "@/auth/AuthProvider";
import { hasPermission, usePermission, PERMS } from "@/lib/perms";
import { ConfirmDialog, type ConfirmOptions } from "@/components/ConfirmDialog";
import { OverviewTab } from "@/features/inspector/OverviewTab";
import { NodesTab } from "@/features/inspector/NodesTab";
import { AppsTab, type LogSink } from "@/features/inspector/AppsTab";
import { LogsTab } from "@/features/cluster-detail/LogsTab";
import { ClusterHeader } from "@/features/cluster-detail/ClusterHeader";
import { ClusterActions, LIFECYCLE, type LifecycleEndpoint } from "@/features/cluster-detail/ClusterActions";
import { ClusterProgress } from "@/features/cluster-detail/ClusterProgress";
import { ClusterRefreshSelect } from "@/features/cluster-detail/ClusterRefreshSelect";
import { useClusterDetailData } from "@/features/cluster-detail/useClusterDetailData";
import { StructureTab } from "@/features/structure/StructureTab";
import { UpdateTab } from "@/features/inspector/UpdateTab";
import { VulnsTab } from "@/features/inspector/VulnsTab";
import { ResourcesTab } from "@/features/inspector/ResourcesTab";
import { BilgeTab } from "@/features/inspector/BilgeTab";
import { BackupsTab } from "@/features/inspector/BackupsTab";
import { ClusterSettingsTab } from "@/features/inspector/ClusterSettingsTab";
import { ClusterBarrelmenTab } from "@/features/inspector/ClusterBarrelmenTab";
import { statusLabelKey } from "@/lib/cluster";
import { webhookAuthEnabled } from "@/lib/clusterConfig";

const REFRESH_STORAGE_KEY = "km_inspector_refresh_ms";

const INSPECTOR_TABS = [
  { id: "overview", labelKey: "cluster.overview.health" },
  { id: "nodes", labelKey: "cluster.nodes.compute" },
  { id: "apps", labelKey: "common.apps" },
  { id: "structure", labelKey: "structure.title" },
  { id: "update", labelKey: "update.update" },
  { id: "vulnerabilities", labelKey: "cluster.vulnerabilities" },
  { id: "resources", labelKey: "cluster.k8s.resources.crds" },
  { id: "garbage", labelKey: "bilge.title" },
  { id: "backups", labelKey: "backups.title" },
  { id: "settings", labelKey: "settings.settings" },
  { id: "barrelmen", labelKey: "barrelmen.title" },
  { id: "logs", labelKey: "cluster.logs" },
] as const;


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
  );  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  // Deep link from domain/app tables: ?namespace=<ns> opens the resources
  // tab with that namespace selected.
  const initialNamespace = useMemo(
    () => new URLSearchParams(window.location.search).get("namespace") ?? undefined,
    [],
  );
  const [tab, setTab] = useState<string>(initialNamespace ? "resources" : "overview");
  const [resourcesNamespace, setResourcesNamespace] = useState<string | undefined>(initialNamespace);
  const [resourcesSearch, setResourcesSearch] = useState("");
  const openNamespace = (ns: string) => {
    setResourcesNamespace(ns);
    setResourcesSearch("");
    setTab("resources");
  };
  // Vulnerability "used by" entries deep-link to the parent workload in
  // the resources tab (pod name, or the workload when no pod is known).
  const openWorkload = (target: { namespace?: string; pod?: string; workload?: string }) => {
    setResourcesNamespace(target.namespace || undefined);
    setResourcesSearch(target.pod || target.workload || "");
    setTab("resources");
  };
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

  const {
    cluster, clustersQuery, isExternal, isExisting, jobStatus, power, inspectable, refreshMsNum,
    inspectQuery, running, jobIsAppJob, isReady, displayStatus, badgeLabel,
    badgeStatus, criValue, cniValue, csiValue, gpuValue, installedCsiIds, installedGpuIds,
  } = useClusterDetailData(ref, refreshMs);
  // Display name for dialogs/toasts: the URL ref may be the cluster ID, but
  // operators should always see the cluster name.
  const clusterName = cluster?.name ?? ref;
  // Bundle install progress comes from the server job, so it survives
  // leaving the page (and reloads).
  const bundleJob =
    jobStatus?.action === "bundle-install" &&
    (jobStatus.state === "running" || jobStatus.state === "failed")
      ? jobStatus
      : undefined;
  const bundlePct = bundleJob
    ? Math.min(100, Math.max(0, Number(bundleJob.progress ?? 0)))
    : 0;
  const bundleFailed = bundleJob?.state === "failed";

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
      toast.error(errText(err, t("cluster.failed")));
    },
  });

  const cancelMutation = useMutation({
    mutationFn: async () =>
      api.post(`/api/jobs/${encodeURIComponent(jobStatus?.id || "")}/cancel`, {}),
    onSuccess: () => {
      toast.warning(t("cluster.cancelling.active.job.for.name", { name: cluster?.name ?? ref }));
      invalidate();
    },
    onError: (err) => toast.error(errText(err, t("cluster.failed"))),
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
    onError: (err) => toast.error(errText(err, t("cluster.failed"))),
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
        actionMutation.mutate({ endpoint, force: false });
      },
      // Deploy confirm carries the force-recreate choice: when
      // checked, existing VMs are deleted and recreated instead of
      // reused (the backend's `force` deploy flag).
      ...(endpoint === "deploy"
        ? {
            checkboxLabel: t("common.force.recreate.existing.vms"),
            onConfirmChecked: async (force: boolean) => {
              setConfirm(null);
              actionMutation.mutate({ endpoint, force });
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
        destroyMutation.mutate({ cleanNodes: false });
      },
      // Optional node clean: kubeadm-reset every node over SSH before
      // the destroy proceeds (the job aborts if a node cannot be
      // cleaned). Matters most for existing-VM clusters, whose
      // machines survive the unregister.
      checkboxLabel: t("cluster.destroy.clean.nodes.first"),
      onConfirmChecked: async (cleanNodes: boolean) => {
        setConfirm(null);
        destroyMutation.mutate({ cleanNodes });
      },
    });
  };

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
    garbage: PERMS.resourcesRead,
    backups: PERMS.resourcesRead,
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
      <ClusterHeader
        cluster={cluster}
        badgeLabel={badgeLabel}
        badgeStatus={badgeStatus}
        serverVersion={inspectQuery.data?.serverVersion}
        isExternal={isExternal}
        criValue={criValue}
        cniValue={cniValue}
        csiValue={csiValue}
        gpuValue={gpuValue}
      >
        <ClusterActions
          isExternal={isExternal}
          isExisting={isExisting}
          isReady={isReady}
          running={running}
          hasNodes={Boolean(cluster.nodes && cluster.nodes.length > 0)}
          canDeploy={canDeploy}
          canPower={canPower}
          canDeleteCluster={canDeleteCluster}
          canCancel={canCancel}
          canKubeconfig={canKubeconfig}
          power={power}
          startDisabled={startDisabled}
          stopDisabled={stopDisabled}
          rebootDisabled={rebootDisabled}
          webhookKubeconfigPending={webhookKubeconfigMutation.isPending}
          clusterHasKubeconfig={Boolean(cluster.kubeconfig)}
          webhookAuthEnabled={webhookAuthEnabled(cluster.config)}
          onLifecycle={askLifecycle}
          onDestroy={askDestroy}
          onCancel={() => void cancelMutation.mutateAsync()}
          onKubeconfig={() => {
            window.location.href = `/api/kubeconfig/${encodeURIComponent(clusterRef(cluster))}`;
          }}
          onWebhookKubeconfig={() => webhookKubeconfigMutation.mutate()}
        />

      </ClusterHeader>

      <ClusterProgress jobStatus={jobStatus} running={running} />


      <ClusterRefreshSelect value={refreshMs} onChange={setRefreshMs} />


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
      {bundleJob ? (
        <div className="mt-3 grid gap-2 rounded-lg border px-3 py-2">
          <div className="flex items-center gap-2 text-sm">
            <span className="flex-1">
              {bundleJob.stage || t("bundles.install.title")}
              <span className="ml-2 text-muted-foreground">{bundlePct}%</span>
              {bundleFailed ? (
                <span className="ml-2 font-semibold text-[var(--danger)]">
                  {t("bundles.install.failed")}
                </span>
              ) : null}
            </span>
            {bundleJob.state === "running" && canCancel ? (
              <Button
                size="sm"
                variant="ghost"
                className="self-center"
                onClick={() => void cancelMutation.mutateAsync()}
              ><X />
                {t("settings.cancel")}
              </Button>
            ) : null}
          </div>
          <Progress value={bundlePct} tone={bundleFailed ? "error" : "default"} />
        </div>
      ) : null}

      <div key={tab} className="hm-view-enter pt-4">
        {tab === "logs" ? (
          <LogsTab
            clusterName={cluster.name}
            refLabel={ref}
            jobStatus={jobStatus}
            running={running}
            jobIsAppJob={jobIsAppJob}
          />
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
          <VulnsTab refLabel={ref} onOpenResource={openWorkload} />
        ) : tab === "resources" ? (
          <ResourcesTab
            refLabel={ref}
            clusterName={clusterName}
            inspectData={inspectQuery.data}
            inspectable={inspectable}
            clusterStatus={displayStatus}
            initialNamespace={resourcesNamespace}
            initialSearch={resourcesSearch}
          />
        ) : tab === "garbage" ? (
          <BilgeTab refLabel={ref} clusterName={clusterName} inspectable={inspectable} onOpenNamespace={openNamespace} />
        ) : tab === "backups" ? (
          <BackupsTab refLabel={ref} onOpenApps={() => setTab("apps")} />
        ) : tab === "settings" ? (
          <ClusterSettingsTab
            refLabel={ref}
            clusterName={clusterName}
            cluster={cluster}
            installedCsiIds={installedCsiIds}
            installedGpuIds={installedGpuIds}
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
