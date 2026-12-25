import { useEffect, useMemo, useRef, useState, memo } from "react";
import { Package, Layers } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import ReactMarkdown from "react-markdown";
import rehypeRaw from "rehype-raw";
import remarkGfm from "remark-gfm";
import { UNSAFE_MD_ELEMENTS } from "@/lib/markdown";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import {
  appMatchesSearch,
  appsById,
  isProvisioningManagedApp,
  type AppJobStatus,
  type CatalogApp,
  type InstalledRelease,
  type ManifestObject,
  type ManifestGroup,
} from "@/lib/apps";
import { statusLabelKey } from "@/lib/cluster";
import { AppValuesDialog, type AppValuesTarget } from "@/features/inspector/AppValuesDialog";
import { InstalledAppsTables } from "@/features/inspector/InstalledAppsTables";
import { ConfirmDialog, type ConfirmOptions } from "@/components/ConfirmDialog";
import { usePermission, PERMS } from "@/lib/perms";
import { InstallAppModal, RequirementsList, type InstallForm } from "@/features/apps/InstallAppModal";
import type { AppBundle } from "@/lib/bundles";
import { BundleCard } from "@/features/bundles/BundleCard";
import { errText } from "@/lib/errors";
import { ACCENT_BADGE, MUTED_BADGE } from "@/lib/styles";

export interface LogSink {
  set: (text: string) => void;
  append: (line: string) => void;
  reset: () => void;
}

/**
 * True only for per-cluster app operations (install/update). The
 * /apps/status endpoint reports idle for cluster lifecycle jobs, but
 * guard here too: adopting a deploy job would capture its logs into
 * the persistent app-log sink and shadow live Logs-tab output.
 */
export function isAppJobStatus(job: AppJobStatus | undefined | null): boolean {
  if (!job) return false;
  return (
    !!job.appId ||
    job.action === "install" ||
    job.action === "update"
  );
}



export function AppDetailModal({
  appId,
  byId,
  onClose,
  onOpenDetail,
}: {
  appId: string | null;
  byId: Map<string, CatalogApp>;
  onClose: () => void;
  onOpenDetail: (id: string) => void;
}) {
  const app = appId ? byId.get(appId) : undefined;
  return (
    <Dialog
      open={appId !== null && !!app}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-h-[92vh] w-[min(94vw,72rem)] overflow-y-auto sm:max-w-none">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-3">
            {app?.iconDataURL ? (
              <img
                src={app.iconDataURL}
                alt=""
                className="h-10 w-10 rounded-[10px] border border-border bg-muted object-cover"
              />
            ) : (
              <span className="flex h-10 w-10 items-center justify-center rounded-[10px] border border-border bg-muted">
                <Package className="h-5 w-5" />
              </span>
            )}
            <span>
              {app?.name}
              <span className="block text-xs font-normal text-muted-foreground">
                {app?.category} • {app?.version}
              </span>
            </span>
          </DialogTitle>
        </DialogHeader>
        <div className="grid gap-4">
          {app ? <RequirementsList app={app} byId={byId} onOpenDetail={onOpenDetail} /> : null}
          <div className="markdown-body max-h-[60vh] overflow-auto break-words text-sm">
            {app?.readme ? (
              <ReactMarkdown
                remarkPlugins={[remarkGfm]}
                rehypePlugins={[rehypeRaw]}
                disallowedElements={UNSAFE_MD_ELEMENTS}
              >
                {app.readme}
              </ReactMarkdown>
            ) : (
              "No README.md provided."
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}



/**
 * Cluster Apps inspector tab (legacy inspector/apps.js +
 * helm_releases.js + app_install_modal.js parity): installed Helm
 * releases and manifest/kustomize apps tables, searchable catalog
 * grid with category filters, install modal with requirements and
 * live job-log polling into the Logs pane sink.
 */
function AppsTabInner({
  refLabel,
  inspectable,
  clusterStatus,
  logSink,
  onOpenNamespace,
}: {
  refLabel: string;
  inspectable: boolean;
  clusterStatus?: string;
  logSink: LogSink;
  onOpenNamespace?: (namespace: string) => void;
}) {
  const { t } = useT();
  const canInstall = usePermission(PERMS.appsInstall);
  const canUninstall = usePermission(PERMS.appsUninstall);
  const canCancelJobs = usePermission(PERMS.jobsCancel);
  const queryClient = useQueryClient();
  const [search, setSearch] = useState("");
  const [category, setCategory] = useState<string | null>(null);
  const [installApp, setInstallApp] = useState<CatalogApp | null>(null);
  const [valuesTarget, setValuesTarget] = useState<AppValuesTarget | null>(null);
  const [detailAppId, setDetailAppId] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  const [installingIds, setInstallingIds] = useState<Set<string>>(new Set());
  const [polling, setPolling] = useState(false);
  const wasRunningRef = useRef(false);
  const lastLogTextRef = useRef("");

  const catalogQuery = useQuery<CatalogApp[]>({
    queryKey: ["apps"],
    queryFn: () => api.get<CatalogApp[]>("/api/apps"),
  });
  const byId = useMemo(() => appsById(catalogQuery.data ?? []), [catalogQuery.data]);

  const releasesQuery = useQuery<InstalledRelease[]>({
    queryKey: ["cluster-apps", refLabel],
    queryFn: () =>
      api.get<InstalledRelease[]>(`/api/clusters/${encodeURIComponent(refLabel)}/apps`),
    enabled: inspectable,
    // Status changes (pending -> deployed, failed) show up without a manual
    // refresh; job events additionally invalidate immediately.
    refetchInterval: 5000,
  });
  const manifestsQuery = useQuery<ManifestObject[]>({
    queryKey: ["cluster-manifest-apps", refLabel],
    queryFn: () =>
      api.get<ManifestObject[]>(`/api/clusters/${encodeURIComponent(refLabel)}/apps/manifests`),
    enabled: inspectable,
    // Same 5s freshness as the releases table (manifest groups change too).
    refetchInterval: 5000,
  });

  const releases = useMemo(() => releasesQuery.data ?? [], [releasesQuery.data]);
  const manifestGroups = useMemo<ManifestGroup[]>(() => {
    const groups = new Map<string, ManifestGroup>();
    for (const o of manifestsQuery.data ?? []) {
      const key = `${o.appId}|${o.release}|${o.namespace || ""}`;
      if (!groups.has(key)) {
        groups.set(key, { appId: o.appId, release: o.release, namespace: o.namespace || "", objects: [] });
      }
      groups.get(key)!.objects.push(o);
    }
    return [...groups.values()];
  }, [manifestsQuery.data]);

  const refreshLists = () => {
    void queryClient.invalidateQueries({ queryKey: ["cluster-apps", refLabel] });
    void queryClient.invalidateQueries({ queryKey: ["cluster-manifest-apps", refLabel] });
  };

  // Available catalog: exclude CNI/LB and already-installed apps.
  const available = useMemo(() => {
    const catalog = catalogQuery.data ?? [];
    const installedSet = new Set(
      releases.flatMap((r) => [
        String(r.name || "").toLowerCase(),
        String(r.chart || "").toLowerCase(),
      ]),
    );
    return catalog.filter((a) => {
      if (isProvisioningManagedApp(a)) return false;
      return !installedSet.has(String(a.id || "").toLowerCase()) &&
        !installedSet.has(String(a.name || "").toLowerCase());
    });
  }, [catalogQuery.data, releases]);

  // Catalog app behind an installed release (name/chart convention).
  const catalogFor = (name?: string, chart?: string): CatalogApp | undefined => {
    const keys = [String(name || "").toLowerCase(), String(chart || "").toLowerCase()].filter(Boolean);
    return (catalogQuery.data ?? []).find(
      (a) =>
        keys.includes(String(a.id || "").toLowerCase()) ||
        keys.includes(String(a.name || "").toLowerCase()),
    );
  };


  const categoryCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const a of available) {
      const cat = String(a.category || "").trim();
      if (cat) counts.set(cat, (counts.get(cat) || 0) + 1);
    }
    return counts;
  }, [available]);

  const [prevCategoryCounts, setPrevCategoryCounts] = useState(categoryCounts);
  if (categoryCounts !== prevCategoryCounts) {
    setPrevCategoryCounts(categoryCounts);
    if (category && !categoryCounts.has(category)) setCategory(null);
  }

  const filteredApps = available.filter(
    (a) =>
      (!category || String(a.category || "").trim() === category) &&
      appMatchesSearch(a, search),
  );

  // --- app job polling (live logs into the Logs pane sink) ---
  const pollTick = async () => {
    let job: AppJobStatus | undefined;
    try {
      job = await api.get<AppJobStatus>(
        `/api/clusters/${encodeURIComponent(refLabel)}/apps/status`,
      );
    } catch {
      return;
    }
    if (!job || job.state === "idle" || !isAppJobStatus(job)) {
      if (wasRunningRef.current) {
        wasRunningRef.current = false;
        setPolling(false);
        refreshLists();
      }
      return;
    }
    if (Array.isArray(job.logs) && job.logs.length > 0) {
      const nextText = job.logs.join("\n") + "\n";
      if (lastLogTextRef.current !== nextText) {
        lastLogTextRef.current = nextText;
        logSink.set(nextText);
      }
    }
    if (job.state === "running") {
      if (job.appId) {
        setInstallingIds((prev) => {
          if (prev.has(job!.appId as string)) return prev;
          const next = new Set(prev);
          next.add(job!.appId as string);
          return next;
        });
      }
      if (!wasRunningRef.current) {
        wasRunningRef.current = true;
        refreshLists();
      }
    } else {
      wasRunningRef.current = false;
      setPolling(false);
      if (job.appId) {
        setInstallingIds((prev) => {
          const next = new Set(prev);
          next.delete(job!.appId as string);
          return next;
        });
      }
      refreshLists();
    }
  };

  useEffect(() => {
    if (!polling) return;
    // Defer the first poll a tick: calling it synchronously here would set
    // state during the effect (cascading render).
    const first = window.setTimeout(() => void pollTick(), 0);
    const timer = window.setInterval(() => void pollTick(), 1500);
    return () => {
      window.clearTimeout(first);
      window.clearInterval(timer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [polling]);

  // Initial probe: adopt an already-running install job.
  useEffect(() => {
    let cancelled = false;
    (async () => {
      try {
        const job = await api.get<AppJobStatus>(
          `/api/clusters/${encodeURIComponent(refLabel)}/apps/status`,
        );
        if (cancelled || !job || job.state !== "running" || !isAppJobStatus(job)) return;
        if (job.appId) setInstallingIds(new Set([job.appId]));
        setPolling(true);
      } catch {
        /* no job running */
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [refLabel]);

  const installMutation = useMutation({
    mutationFn: async ({ app, form }: { app: CatalogApp; form: InstallForm }) =>
      api.post("/api/apps/install", {
        appId: app.id,
        cluster: refLabel,
        namespace: form.namespace.trim() || app.defaultNamespace || "default",
        release: form.release.trim() || app.id,
        version: form.version,
        valuesYaml: form.valuesYaml,
        force: form.force,
        fields: form.fields,
      }),
    onSuccess: (_data, vars) => {
      setInstallingIds((prev) => new Set(prev).add(vars.app.id));
      setPolling(true);
      // Close the install dialog only once the job is accepted: a rejected
      // install keeps the form (and the user's edits) open.
      setInstallApp(null);
    },
    onError: (err, vars) => {
      setInstallingIds((prev) => {
        const next = new Set(prev);
        next.delete(vars.app.id);
        return next;
      });
      logSink.append(`[ERROR] Installation failed: ${errText(err, "")}`);
      toast.error(errText(err, t("apps.installation.failed")));
    },
  });

  /** Starts the install job for one catalog app (shared by the modal and the bundle wizard). */
  const installCatalogApp = (app: CatalogApp, form: InstallForm) => {
    if (installingIds.has(app.id)) return;
    setInstallingIds((prev) => new Set(prev).add(app.id));
    logSink.reset();
    lastLogTextRef.current = "";
    installMutation.mutate({ app, form });
  };

  const submitInstall = (form: InstallForm) => {
    if (!installApp) return;
    installCatalogApp(installApp, form);
  };

  // --- bundle install wizard (apps in the bundle's resolved order) ---
  const bundlesQuery = useQuery<{ bundles?: AppBundle[] }>({
    queryKey: ["bundles"],
    queryFn: () => api.get<{ bundles?: AppBundle[] }>("/api/bundles"),
  });
  const bundles = bundlesQuery.data?.bundles ?? [];
  const [wizard, setWizard] = useState<{
    bundle: AppBundle;
    steps: { appId: string; alternatives: string[]; chosen?: string; form?: InstallForm }[];
    index: number;
  } | null>(null);
  const wizardStep = wizard ? wizard.steps[wizard.index] : undefined;
  const wizardApp = wizardStep?.chosen ? (byId.get(wizardStep.chosen) ?? null) : null;

  const startBundle = (bundle: AppBundle) => {
    const installed = new Set(
      releases.flatMap((r) => [String(r.name).toLowerCase(), String(r.chart).toLowerCase()]),
    );
    const steps = bundle.apps
      .map((a) => {
        const alternatives = a.id
          .split("|")
          .map((id) => id.trim())
          .filter((id) => byId.has(id));
        return { appId: alternatives[0] ?? a.id, alternatives };
      })
      .filter((step) => byId.has(step.appId))
      // One installed alternative satisfies a single-app entry; alternative
      // groups still ask (installed candidates are marked in the chooser).
      .filter(
        (step) =>
          step.alternatives.length > 1 ||
          !step.alternatives.some(
            (id) =>
              installed.has(id.toLowerCase()) ||
              installed.has(String(byId.get(id)?.name ?? "").toLowerCase()),
          ),
      )
      .map((step) => ({
        ...step,
        chosen: step.alternatives.length === 1 ? step.alternatives[0] : undefined,
      }));
    if (steps.length === 0) {
      toast.info(t("bundles.install.nothing"));
      return;
    }
    setWizard({ bundle, steps, index: 0 });
  };

  /** Pick one app of an alternative group for the current step. */
  const chooseAlternative = (id: string) => {
    if (!wizard) return;
    const steps = wizard.steps.map((step, i) =>
      i === wizard.index ? { ...step, chosen: id } : step,
    );
    setWizard({ ...wizard, steps });
  };
  const choosing = !!wizardStep && wizardStep.alternatives.length > 1 && !wizardStep.chosen;

  /** Close the wizard (a running bundle install keeps going in the background). */
  const closeWizard = () => setWizard(null);
  const cancelMutation = useMutation({
    mutationFn: async () => api.post(`/api/clusters/${encodeURIComponent(refLabel)}/apps/cancel`),
    onSuccess: (_data, _vars, ctx) => {
      void ctx;
    },
  });

  const cancelInstall = (appId: string) => {
    cancelMutation.mutate(undefined, {
      onSuccess: () => {
        setInstallingIds((prev) => {
          const next = new Set(prev);
          next.delete(appId);
          return next;
        });
        toast.warning("Installation cancelled");
        setPolling(true);
      },
      onError: (err) => {
        toast.error(errText(err, t("apps.installation.failed")));
      },
    });
  };


  const uninstallMutation = useMutation({
    mutationFn: async (r: InstalledRelease) =>
      api.del(
        `/api/clusters/${encodeURIComponent(refLabel)}/apps/${encodeURIComponent(r.namespace)}/${encodeURIComponent(r.name)}`,
      ) as Promise<{ output?: string }>,
    onSuccess: (data, r) => {
      if (data?.output) {
        for (const line of String(data.output).trim().split("\n")) logSink.append(line);
      }
      setInstallingIds(new Set());
      lastLogTextRef.current = "";
      logSink.append(t("apps.info.release.uninstalled.successfully.rel", { rel: r.name }));
      toast.success(t("apps.uninstalled.rel", { rel: r.name }));
      refreshLists();
    },
    onError: (err, r) => {
      logSink.append(
        t("apps.error.uninstall.failed.message", { message: errText(err, "") }),
      );
      toast.error(errText(err, t("apps.installation.failed")));
      void r;
    },
  });

  const askUninstall = (r: InstalledRelease) => {
    setConfirm({
      title: t("apps.uninstall.application"),
      message: t("apps.uninstall.release.from.namespace.rel.ns", { rel: r.name, ns: r.namespace }),
      confirmText: t("apps.uninstall"),
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        logSink.reset();
        lastLogTextRef.current = "";
        logSink.append(
          t("apps.info.uninstalling.release.from.namespace.rel.ns", { rel: r.name, ns: r.namespace }),
        );
        uninstallMutation.mutate(r);
      },
    });
  };

  const deleteManifestMutation = useMutation({
    mutationFn: async (g: ManifestGroup) =>
      api.post<{ deleted?: number }>(`/api/clusters/${encodeURIComponent(refLabel)}/apps/uninstall`, {
        appId: g.appId,
        release: g.release,
        namespace: g.namespace,
      }),
    onSuccess: (data, g) => {
      toast.success(
        t("apps.deleted.object.s.for.count.app", { count: data?.deleted ?? "", app: g.appId }),
      );
      refreshLists();
    },
    onError: (err) => toast.error(errText(err, "Failed to delete manifest app")),
  });

  // Bulk actions run sequentially: one app job per cluster at a time, and
  // each uninstall finishes before the next starts.
  const bulkUninstallMutation = useMutation({
    mutationFn: async (list: InstalledRelease[]) => {
      for (const r of list) {
        await api.del(
          `/api/clusters/${encodeURIComponent(refLabel)}/apps/${encodeURIComponent(r.namespace)}/${encodeURIComponent(r.name)}`,
        );
      }
    },
    onSuccess: (_data, list) => {
      toast.warning(t("apps.uninstalled.count", { count: list.length }));
      refreshLists();
    },
    onError: (err) => toast.error(errText(err)),
  });
  const askBulkUninstall = (list: InstalledRelease[]) =>
    setConfirm({
      title: t("apps.uninstall.selected.action", { count: list.length }),
      message: t("apps.uninstall.selected.confirm", { count: list.length }),
      confirmText: t("apps.uninstall.application"),
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        await bulkUninstallMutation.mutateAsync(list);
      },
    });
  const bulkDeleteGroupsMutation = useMutation({
    mutationFn: async (list: ManifestGroup[]) => {
      for (const g of list) {
        await api.post(`/api/clusters/${encodeURIComponent(refLabel)}/apps/uninstall`, {
          appId: g.appId,
          release: g.release,
          namespace: g.namespace,
        });
      }
    },
    onSuccess: (_data, list) => {
      toast.success(t("apps.manifest.groups.deleted", { count: list.length }));
      refreshLists();
    },
    onError: (err) => toast.error(errText(err)),
  });
  const askBulkDeleteGroups = (list: ManifestGroup[]) =>
    setConfirm({
      title: t("inspector.delete.selected.action", { count: list.length }),
      message: t("apps.bulk.delete.confirm", { count: list.length }),
      confirmText: t("apps.delete"),
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        await bulkDeleteGroupsMutation.mutateAsync(list);
      },
    });

  const askDeleteManifest = (g: ManifestGroup) => {
    setConfirm({
      title: "Delete Manifest App",
      message: `Delete all labeled objects for "${g.appId}" (release "${g.release}"${g.namespace ? `, namespace "${g.namespace}"` : ""})? This permanently deletes those Kubernetes resources.`,
      confirmText: "Delete",
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        await deleteManifestMutation.mutateAsync(g);
      },
    });
  };

  const statusText = t(statusLabelKey(clusterStatus) || clusterStatus || "unknown");

  return (
    <div>
      {wizard ? (
        <div className="mb-4 flex flex-wrap items-center gap-2 rounded-lg border border-[color-mix(in_oklch,var(--accent-blue)_40%,transparent)] bg-[color-mix(in_oklch,var(--accent-blue)_8%,transparent)] px-3 py-2 text-sm">
          <Layers className="h-4 w-4 text-[var(--accent-blue)]" />
          <span className="font-semibold">{wizard.bundle.name}</span>
          <span className="text-xs text-muted-foreground">
            {t("bundles.install.step", { index: wizard.index + 1, count: wizard.steps.length })}
          </span>
          <span className="text-xs">{wizardApp?.name ?? wizardStep?.appId}</span>
          <div className="ml-auto flex gap-2">
            <Button size="sm" variant="ghost" onClick={closeWizard}>
              {t("settings.cancel")}
            </Button>
          </div>
        </div>
      ) : null}

      <InstalledAppsTables
        releases={releases}
        manifestGroups={manifestGroups}
        byId={byId}
        canUninstall={canUninstall}
        inspectable={inspectable}
        releasesLoading={releasesQuery.isPending}
        statusText={statusText}
        onRefresh={refreshLists}
        releasesError={releasesQuery.isError ? releasesQuery.error : undefined}
        manifestsLoading={manifestsQuery.isPending}
        manifestsError={manifestsQuery.isError ? manifestsQuery.error : undefined}
        onOpenNamespace={onOpenNamespace}
        onUninstallRelease={askUninstall}
        onEditValues={(r) =>
          setValuesTarget({
            namespace: r.namespace,
            release: r.name,
            appId: catalogFor(r.name, r.chart)?.id,
          })
        }
        onUninstallGroup={askDeleteManifest}
        onBulkUninstall={askBulkUninstall}
        onBulkDeleteGroups={askBulkDeleteGroups}
      />

      {bundles.length > 0 ? (
        <section className="mb-6">
          <div className="mb-2 flex items-center gap-2">
            <h3 className="text-base font-semibold">{t("bundles.title")}</h3>
            <span className="text-sm text-muted-foreground">{t("bundles.install.hint")}</span>
          </div>
          <div className="grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
            {bundles.map((bundle) => (
              <BundleCard
                key={bundle.id}
                bundle={bundle}
                catalog={byId}
                meta={bundle.version || ""}
                action={
                  <Button
                    size="sm"
                    className="ml-auto"
                    disabled={wizard !== null || polling || installMutation.isPending}
                    onClick={() => startBundle(bundle)}
                  >
                    {t("bundles.install")}
                  </Button>
                }
              />
            ))}
          </div>
        </section>
      ) : null}

      {/* Available applications */}
      <section>
        <div className="mb-3">
          <h3 className="text-base font-semibold">{t("apps.available.applications")}</h3>
          <span className="text-sm text-muted-foreground">
            {t("apps.install.helm.charts.kustomize.bundles.or")}
          </span>
        </div>
        <div className="mb-3 max-w-md">
          <Input
            type="search"
            placeholder={t("apps.search.apps")}
            aria-label={t("apps.search.apps")}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </div>
        <div className="mb-4 flex flex-wrap gap-2" role="group" aria-label="Filter applications by category">
          <Button
            size="sm"
            variant={category === null ? "default" : "outline"}
            onClick={() => setCategory(null)}
          >
            All ({available.length})
          </Button>
          {[...categoryCounts.keys()].sort().map((cat) => (
            <Button
              key={cat}
              size="sm"
              variant={category === cat ? "default" : "outline"}
              onClick={() => setCategory(cat)}
            >
              {cat} ({categoryCounts.get(cat)})
            </Button>
          ))}
        </div>

        {catalogQuery.isPending ? (
          <p className="text-sm text-muted-foreground">{t("apps.loading.catalog")}</p>
        ) : catalogQuery.isError ? (
          <p className="text-sm text-destructive">
            {t("apps.failed.to.load.catalog.message", {
              message: errText(catalogQuery.error, ""),
            })}
          </p>
        ) : available.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            All catalog applications are already installed in this cluster.
          </p>
        ) : filteredApps.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {search.trim()
              ? t("apps.no.applications.found")
              : "No applications found in this category."}
          </p>
        ) : (
          <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {filteredApps.map((app) => {
              const isBusy = installingIds.has(app.id);
              return (
                <div
                  key={app.id}
                  className="flex flex-col justify-between gap-3 rounded-lg border bg-card p-4"
                >
                  <div>
                    <div className="mb-2 flex items-center gap-3">
                      {app.iconDataURL ? (
                        <img
                          src={app.iconDataURL}
                          alt={app.name}
                          className="h-11 w-11 rounded-[10px] border border-border bg-muted object-cover"
                        />
                      ) : (
                        <span className="flex h-11 w-11 items-center justify-center rounded-[10px] border border-border bg-muted">
                          <Package className="h-5 w-5" />
                        </span>
                      )}
                      <div>
                        <div className="text-base font-bold">{app.name}</div>
                        <div className="mt-1 flex flex-wrap gap-1.5">
                          <span className={ACCENT_BADGE}>
                            {String(app.type || "app").toUpperCase()}
                          </span>
                          {app.builtIn ? (
                            <span className={ACCENT_BADGE}>{t("bundles.filter.builtin")}</span>
                          ) : null}
                          <span className={MUTED_BADGE}>
                            {String(app.category || "Unknown").toUpperCase()}
                          </span>
                          {!app.builtIn ? (
                            <span className="rounded-full bg-muted px-2 py-0.5 text-[11px]">
                              {app.source
                                ? `${t("apps.source.remote")}: ${app.source.replace(/^repo:/, "")}`
                                : "Custom"}
                            </span>
                          ) : null}
                        </div>
                      </div>
                    </div>
                    <p className="text-sm text-muted-foreground">{app.description || ""}</p>
                    <div className="mt-2">
                      <RequirementsList app={app} byId={byId} onOpenDetail={setDetailAppId} />
                    </div>
                  </div>
                  <div className="flex items-center justify-between gap-2 border-t pt-2.5">
                    <span className="text-xs text-muted-foreground">{app.version || ""}</span>
                    <div className="flex items-center gap-1.5">
                      {isBusy && canCancelJobs ? (
                        <Button
                          variant="destructive"
                          size="sm"
                          onClick={() => cancelInstall(app.id)}
                        >
                          Cancel
                        </Button>
                      ) : null}
                      {canInstall ? (
                        <Button
                          size="sm"
                          disabled={isBusy}
                          onClick={() => setInstallApp(app)}
                        >
                          {isBusy ? "Installing..." : "Install"}
                        </Button>
                      ) : null}
                    </div>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </section>

      <Dialog open={choosing} onOpenChange={(next) => !next && closeWizard()}>
        <DialogContent className="sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t("bundles.install.choose")}</DialogTitle>
          </DialogHeader>
          <div className="grid gap-2">
            {wizardStep?.alternatives.map((id) => {
              const app = byId.get(id);
              return (
                <button
                  key={id}
                  type="button"
                  className="flex items-center gap-3 rounded-xl border bg-card p-4 text-left transition-colors hover:bg-muted/40"
                  onClick={() => chooseAlternative(id)}
                >
                  {app?.iconDataURL ? (
                    <img
                      src={app.iconDataURL}
                      alt=""
                      className="h-8 w-8 shrink-0 rounded-lg border bg-muted object-cover"
                    />
                  ) : (
                    <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border bg-muted">
                      <Package className="h-4 w-4" />
                    </span>
                  )}
                  <span className="min-w-0 flex-1">
                    <span className="flex items-center gap-2">
                      <span className="truncate text-sm font-bold">{app?.name ?? id}</span>
                      {releases.some(
                        (r) =>
                          String(r.name).toLowerCase() === id.toLowerCase() ||
                          String(r.chart).toLowerCase() === id.toLowerCase(),
                      ) ? (
                        <span className="rounded-full bg-muted px-1.5 text-[10px] font-semibold uppercase">
                          {t("apps.installed")}
                        </span>
                      ) : null}
                    </span>
                    <span className="line-clamp-2 text-xs text-muted-foreground">
                      {app?.description ?? id}
                    </span>
                  </span>
                </button>
              );
            })}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={closeWizard}>
              {t("settings.cancel")}
            </Button>
            {wizard && wizard.index > 0 ? (
              <Button
                variant="outline"
                onClick={() => setWizard({ ...wizard, index: wizard.index - 1 })}
              >
                {t("apps.wizard.previous")}
              </Button>
            ) : null}
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <InstallAppModal
        app={installApp ?? wizardApp}
        initial={installApp ? undefined : wizard?.steps[wizard.index].form}
        byId={byId}
        onClose={() => {
          setInstallApp(null);
          closeWizard();
        }}
        onSubmit={(form) => {
          if (wizard && wizardApp) {
            const steps = wizard.steps.map((step, i) =>
              i === wizard.index ? { ...step, form } : step,
            );
            if (wizard.index >= steps.length - 1) {
              const bundle = wizard.bundle;
              setWizard(null);
              void api
                .post(`/api/clusters/${encodeURIComponent(refLabel)}/bundles/install`, {
                  bundleId: bundle.id,
                  name: bundle.name,
                  steps: steps
                    .filter((step) => !!step.form)
                    .map((step) => ({
                      appId: step.chosen ?? step.appId,
                      namespace: step.form!.namespace,
                      release: step.form!.release,
                      version: step.form!.version,
                      valuesYaml: step.form!.valuesYaml,
                      force: step.form!.force,
                      fields: step.form!.fields,
                    })),
                })
                .then(() => {
                  toast.success(t("bundles.install.started", { name: bundle.name }));
                  void queryClient.invalidateQueries({ queryKey: ["cluster-status", refLabel] });
                })
                .catch((err) => toast.error(errText(err)));
            } else {
              setWizard({ ...wizard, steps, index: wizard.index + 1 });
            }
            return;
          }
          submitInstall(form);
        }}
        submitting={installMutation.isPending}
        onOpenDetail={setDetailAppId}
        clusterRef={refLabel}
        step={
          wizard
            ? {
                index: wizard.index,
                count: wizard.steps.length,
                onPrevious: (form) => {
                  const steps = wizard.steps.map((step, i) =>
                    i === wizard.index ? { ...step, form } : step,
                  );
                  setWizard({ ...wizard, steps, index: Math.max(0, wizard.index - 1) });
                },
              }
            : undefined
        }
        submitLabel={
          wizard
            ? wizard.index >= wizard.steps.length - 1
              ? t("apps.wizard.finish")
              : t("apps.wizard.next")
            : undefined
        }
      />
      <AppDetailModal
        appId={detailAppId}
        byId={byId}
        onClose={() => setDetailAppId(null)}
        onOpenDetail={setDetailAppId}
      />
      <AppValuesDialog
        refLabel={refLabel}
        target={valuesTarget}
        onClose={() => setValuesTarget(null)}
      />
      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </div>
  );
}

export const AppsTab = memo(AppsTabInner);
