import { useEffect, useMemo, useRef, useState, memo } from "react";
import { ExternalLink, Package, RefreshCw, Rocket } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import ReactMarkdown from "react-markdown";
import rehypeRaw from "rehype-raw";
import remarkGfm from "remark-gfm";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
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
import {
  appMatchesSearch,
  appsById,
  hasRequirements,
  isProvisioningManagedApp,
  requirementGroups,
  suggestedApps,
  type AppJobStatus,
  type CatalogApp,
  type InstalledRelease,
  type ManifestObject,
} from "@/lib/apps";
import { statusLabelKey } from "@/lib/cluster";
import { ConfirmDialog, type ConfirmOptions } from "@/features/clusters/ConfirmDialog";
import { AppFieldsForm } from "@/features/clusters/AppFieldInputs";
import { usePermission, PERMS } from "@/lib/perms";
import { StatusBadge } from "@/features/clusters/StatusBadge";
import { cn } from "@/lib/utils";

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

function errMessage(err: unknown, fallback: string): string {
  if (err instanceof ApiError) {
    try {
      const parsed = JSON.parse(err.body) as { error?: string; message?: string };
      return parsed.error ?? parsed.message ?? fallback;
    } catch {
      return err.body || fallback;
    }
  }
  return fallback;
}

function AccessLink({ url }: { url?: string }) {
  const { t } = useT();
  if (!url) return null;
  let label = url;
  try {
    label = new URL(url).host || url;
  } catch {
    /* keep raw */
  }
  return (
    <>
      <br />
      <a
        href={url}
        target="_blank"
        rel="noopener noreferrer"
        title={t("apps.open.web.ui")}
        className="inline-flex items-center gap-1 text-sm text-primary hover:underline"
      >
        <ExternalLink className="h-3.5 w-3.5" />
        {label}
      </a>
    </>
  );
}

function RequirementItem({
  id,
  byId,
  onOpenDetail,
}: {
  id: string;
  byId: Map<string, CatalogApp>;
  onOpenDetail: (id: string) => void;
}) {
  const dep = byId.get(id);
  const name = dep?.name || id;
  const icon = dep?.iconDataURL ? (
    <img src={dep.iconDataURL} alt="" className="mr-1.5 inline h-5 w-5 rounded object-cover" />
  ) : null;
  const label = <span>{name}</span>;
  if (!dep) {
    return (
      <span title="Not found in the app catalog" className="inline-flex items-center">
        {icon}
        {label}
      </span>
    );
  }
  return (
    <button
      type="button"
      className="inline-flex items-center text-primary hover:underline"
      title={`${name}${dep.version ? ` (${dep.version})` : ""} — view details`}
      onClick={() => onOpenDetail(id)}
    >
      {icon}
      {label}
    </button>
  );
}

/** Requirements/suggestions list (legacy renderRequirementsHTML parity). */
export function RequirementsList({
  app,
  byId,
  onOpenDetail,
}: {
  app: CatalogApp;
  byId: Map<string, CatalogApp>;
  onOpenDetail: (id: string) => void;
}) {
  const groups = requirementGroups(app);
  const suggested = suggestedApps(app);
  if (!groups.length && !suggested.length) return null;
  return (
    <div className="app-requirements">
      {groups.length > 0 ? (
        <div className="mb-1">
          <div className="text-xs font-semibold">Requires</div>
          <ul className="mt-2 list-disc pl-5">
            {groups.map((group, gi) => (
              <li key={gi} className="text-sm">
                {group.map((id, ii) => (
                  <span key={id}>
                    {ii > 0 ? <span className="mx-1 text-muted-foreground">or</span> : null}
                    <RequirementItem id={id} byId={byId} onOpenDetail={onOpenDetail} />
                  </span>
                ))}
                {group.length > 1 ? (
                  <span className="ml-1 text-xs text-muted-foreground">— any one of these</span>
                ) : null}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      {suggested.length > 0 ? (
        <div>
          <div className="text-xs font-semibold">Suggested</div>
          <ul className="mt-2 list-disc pl-5">
            {suggested.map((id) => (
              <li key={id} className="text-sm">
                <RequirementItem id={id} byId={byId} onOpenDetail={onOpenDetail} />
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </div>
  );
}

interface InstallForm {
  namespace: string;
  release: string;
  valuesYaml: string;
  force: boolean;
  /** Values for the app's declared schema fields (.Fields.*). */
  fields: Record<string, string>;
}

function InstallModal({
  app,
  byId,
  onClose,
  onSubmit,
  submitting,
  onOpenDetail,
}: {
  app: CatalogApp | null;
  byId: Map<string, CatalogApp>;
  onClose: () => void;
  onSubmit: (form: InstallForm) => void;
  submitting: boolean;
  onOpenDetail: (id: string) => void;
}) {
  const { t } = useT();
  const [form, setForm] = useState<InstallForm>({
    namespace: "default",
    release: "",
    valuesYaml: "",
    force: false,
    fields: {},
  });

  useEffect(() => {
    if (app) {
      setForm({
        namespace: app.defaultNamespace || "default",
        release: app.id,
        valuesYaml: app.defaultValues || "",
        force: false,
        fields: Object.fromEntries(
          (app.fields ?? []).map((f) => [f.key, f.default ?? ""]),
        ),
      });
    }
  }, [app]);

  if (!app) return null;
  const requires = requirementGroups(app);
  const showRequirements = hasRequirements(app);
  const missingRequired = (app.fields ?? []).some(
    (f) => f.required && !(form.fields[f.key] ?? f.default ?? "").trim(),
  );

  return (
    <Dialog
      open={app !== null}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-h-[92vh] w-[min(94vw,72rem)] overflow-y-auto sm:max-w-none">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-3">
            {app.iconDataURL ? (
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
              {`Install ${app.name}`}
              <span className="block text-xs font-normal text-muted-foreground">
                {app.category} • {app.version}
              </span>
            </span>
          </DialogTitle>
        </DialogHeader>

        <div className="grid gap-4">
          <div>
            <Label>{t("apps.readme.md")}</Label>
            <div className="markdown-body mt-1 max-h-[300px] overflow-auto break-words rounded-md border p-3 text-sm">
              {app.readme ? (
                <ReactMarkdown remarkPlugins={[remarkGfm]} rehypePlugins={[rehypeRaw]}>{app.readme}</ReactMarkdown>
              ) : (
                "No README.md provided."
              )}
            </div>
          </div>

          {showRequirements ? (
            <div className="rounded-md border p-3">
              <RequirementsList app={app} byId={byId} onOpenDetail={onOpenDetail} />
              <p className="mt-2 text-xs text-muted-foreground">
                {requires.length > 0
                  ? "Missing required dependencies are installed automatically before this app — or tick “Install anyway” below to skip them. Click a name to view its details."
                  : "Suggested apps are optional companions — they are not installed automatically. Click a name to view its details."}
              </p>
            </div>
          ) : null}

          <div className="grid gap-3 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <Label>{t("apps.target.namespace")}</Label>
              <Input
                value={form.namespace}
                placeholder="argocd"
                aria-label={t("apps.target.namespace")}
                onChange={(e) => setForm((f) => ({ ...f, namespace: e.target.value }))}
              />
            </div>
            <div className="grid gap-1.5">
              <Label>{t("apps.release.name")}</Label>
              <Input
                value={form.release}
                placeholder="argocd"
                aria-label={t("apps.release.name")}
                onChange={(e) => setForm((f) => ({ ...f, release: e.target.value }))}
              />
            </div>
          </div>

          {(app.fields?.length ?? 0) > 0 ? (
            <div className="grid gap-2">
              <Label>{t("apps.install.fields")}</Label>
              <AppFieldsForm
                fields={app.fields ?? []}
                values={form.fields}
                disabled={submitting}
                onChange={(key, v) =>
                  setForm((f) => ({ ...f, fields: { ...f.fields, [key]: v } }))
                }
              />
            </div>
          ) : null}

          {requires.length > 0 ? (
            <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
              <Checkbox
                checked={form.force}
                aria-label="Install anyway — skip required dependencies"
                onCheckedChange={(v) => setForm((f) => ({ ...f, force: v === true }))}
              />
              Install anyway — skip required dependencies
            </label>
          ) : null}

          {app.type === "helm" ? (
            <div className="grid gap-1.5">
              <Label>{t("apps.helm.values.override.values.yaml")}</Label>
              <Textarea
                rows={7}
                spellCheck={false}
                className="font-mono text-xs"
                value={form.valuesYaml}
                aria-label={t("apps.helm.values.override.values.yaml")}
                onChange={(e) => setForm((f) => ({ ...f, valuesYaml: e.target.value }))}
              />
            </div>
          ) : null}
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t("settings.cancel")}
          </Button>
          <Button disabled={submitting || missingRequired} onClick={() => onSubmit(form)}>
            <Rocket className="mr-1 h-4 w-4" />
            {submitting ? "Installing..." : "Install"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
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
              <ReactMarkdown remarkPlugins={[remarkGfm]} rehypePlugins={[rehypeRaw]}>{app.readme}</ReactMarkdown>
            ) : (
              "No README.md provided."
            )}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}

interface ManifestGroup {
  appId: string;
  release: string;
  namespace: string;
  objects: ManifestObject[];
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
}: {
  refLabel: string;
  inspectable: boolean;
  clusterStatus?: string;
  logSink: LogSink;
}) {
  const { t } = useT();
  const canInstall = usePermission(PERMS.appsInstall);
  const canUninstall = usePermission(PERMS.appsUninstall);
  const canCancelJobs = usePermission(PERMS.jobsCancel);
  const queryClient = useQueryClient();
  const [search, setSearch] = useState("");
  const [category, setCategory] = useState<string | null>(null);
  const [installApp, setInstallApp] = useState<CatalogApp | null>(null);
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
  });
  const manifestsQuery = useQuery<ManifestObject[]>({
    queryKey: ["cluster-manifest-apps", refLabel],
    queryFn: () =>
      api.get<ManifestObject[]>(`/api/clusters/${encodeURIComponent(refLabel)}/apps/manifests`),
    enabled: inspectable,
  });

  const releases = releasesQuery.data ?? [];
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

  const categoryCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const a of available) {
      const cat = String(a.category || "").trim();
      if (cat) counts.set(cat, (counts.get(cat) || 0) + 1);
    }
    return counts;
  }, [available]);

  useEffect(() => {
    if (category && !categoryCounts.has(category)) setCategory(null);
  }, [category, categoryCounts]);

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
    void pollTick();
    const timer = window.setInterval(() => void pollTick(), 1500);
    return () => window.clearInterval(timer);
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
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [refLabel]);

  const installMutation = useMutation({
    mutationFn: async ({ app, form }: { app: CatalogApp; form: InstallForm }) =>
      api.post("/api/apps/install", {
        appId: app.id,
        cluster: refLabel,
        namespace: form.namespace.trim() || app.defaultNamespace || "default",
        release: form.release.trim() || app.id,
        valuesYaml: form.valuesYaml,
        force: form.force,
        fields: form.fields,
      }),
    onSuccess: (_data, vars) => {
      setInstallingIds((prev) => new Set(prev).add(vars.app.id));
      setPolling(true);
    },
    onError: (err, vars) => {
      setInstallingIds((prev) => {
        const next = new Set(prev);
        next.delete(vars.app.id);
        return next;
      });
      logSink.append(`[ERROR] Installation failed: ${errMessage(err, "")}`);
      toast.error(errMessage(err, t("apps.installation.failed")));
    },
  });

  const submitInstall = (form: InstallForm) => {
    if (!installApp || installingIds.has(installApp.id)) return;
    const app = installApp;
    setInstallingIds((prev) => new Set(prev).add(app.id));
    setInstallApp(null);
    logSink.reset();
    lastLogTextRef.current = "";
    installMutation.mutate({ app, form });
  };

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
        console.error("Failed to cancel installation:", err);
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
        t("apps.error.uninstall.failed.message", { message: errMessage(err, "") }),
      );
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
        await uninstallMutation.mutateAsync(r);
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
    onError: (err) => toast.error(errMessage(err, "Failed to delete manifest app")),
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
      {/* Installed Helm releases */}
      <section className="mb-6">
        <div className="mb-2 flex items-center justify-between">
          <h3 className="text-base font-semibold">{t("apps.installed.applications")}</h3>
          <Button variant="outline" size="sm" className="gap-1" onClick={refreshLists}>
            <RefreshCw className="h-3.5 w-3.5" />
            Refresh
          </Button>
        </div>
        <div className="rounded-lg border">
          <Table>
            <colgroup>
              <col style={{ width: "20%" }} />
              <col style={{ width: "16%" }} />
              <col style={{ width: "24%" }} />
              <col style={{ width: "14%" }} />
              <col style={{ width: "14%" }} />
              <col style={{ width: "12%" }} />
            </colgroup>
            <TableHeader>
              <TableRow>
                <TableHead>{t("apps.release")}</TableHead>
                <TableHead>{t("apps.namespace")}</TableHead>
                <TableHead>{t("apps.chart")}</TableHead>
                <TableHead>{t("apps.app.version")}</TableHead>
                <TableHead>{t("update.status")}</TableHead>
                <TableHead className="text-right">{t("update.actions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {!inspectable ? (
                <TableRow>
                  <TableCell colSpan={6} className="text-muted-foreground">
                    {t("apps.cluster.is.installed.helm.releases.unavailable.status", {
                      status: statusText,
                    })}
                  </TableCell>
                </TableRow>
              ) : releasesQuery.isPending ? (
                <TableRow>
                  <TableCell colSpan={6} className="text-muted-foreground">
                    {t("apps.loading.installed.releases")}
                  </TableCell>
                </TableRow>
              ) : releasesQuery.isError ? (
                <TableRow>
                  <TableCell colSpan={6} className="text-muted-foreground">
                    {errMessage(releasesQuery.error, "Unable to fetch installed apps")}
                  </TableCell>
                </TableRow>
              ) : releases.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={6} className="text-muted-foreground">
                    No applications installed in this cluster yet.
                  </TableCell>
                </TableRow>
              ) : (
                releases.map((r) => (
                  <TableRow key={`${r.namespace}/${r.name}`}>
                    <TableCell>
                      <strong>{r.name}</strong>
                      <AccessLink url={r.url} />
                    </TableCell>
                    <TableCell>
                      <span className="rounded-full bg-muted px-2 py-0.5 text-xs">{r.namespace}</span>
                    </TableCell>
                    <TableCell>{r.chart}</TableCell>
                    <TableCell className="text-muted-foreground">{r.appVersion || "—"}</TableCell>
                    <TableCell>
                      <StatusBadge
                        status={r.status === "deployed" ? "ready" : "running"}
                        label={r.status}
                      />
                    </TableCell>
                    <TableCell>
                      <div className="flex justify-end">
                        {canUninstall ? (
                          <Button
                            variant="destructive"
                            size="sm"
                            onClick={() => askUninstall(r)}
                          >
                            Uninstall
                          </Button>
                        ) : null}
                      </div>
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </div>
      </section>

      {/* Installed manifest/kustomize apps */}
      <section className="mb-6">
        <div className="mb-2">
          <h3 className="text-base font-semibold">{t("common.manifest.kustomize.apps")}</h3>
          <span className="text-sm text-muted-foreground">
            Objects installed from labeled manifests (<code>{t("apps.harbormaster.io.app")}</code>) —
            deletable by label.
          </span>
        </div>
        <div className="rounded-lg border">
          <Table>
            <colgroup>
              <col style={{ width: "26%" }} />
              <col style={{ width: "18%" }} />
              <col style={{ width: "22%" }} />
              <col style={{ width: "20%" }} />
              <col style={{ width: "14%" }} />
            </colgroup>
            <TableHeader>
              <TableRow>
                <TableHead>{t("apps.app")}</TableHead>
                <TableHead>{t("apps.release")}</TableHead>
                <TableHead>{t("apps.namespace")}</TableHead>
                <TableHead>{t("apps.objects")}</TableHead>
                <TableHead className="text-right">{t("update.actions")}</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {!inspectable ? (
                <TableRow>
                  <TableCell colSpan={5} className="text-muted-foreground">
                    {t("apps.cluster.is.manifest.apps.unavailable.status", { status: statusText })}
                  </TableCell>
                </TableRow>
              ) : manifestsQuery.isPending ? (
                <TableRow>
                  <TableCell colSpan={5} className="text-muted-foreground">
                    {t("apps.loading.manifest.apps")}
                  </TableCell>
                </TableRow>
              ) : manifestsQuery.isError ? (
                <TableRow>
                  <TableCell colSpan={5} className="text-muted-foreground">
                    {errMessage(manifestsQuery.error, "Unable to fetch manifest apps")}
                  </TableCell>
                </TableRow>
              ) : manifestGroups.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={5} className="text-muted-foreground">
                    No manifest or kustomize apps installed (no labeled objects found).
                  </TableCell>
                </TableRow>
              ) : (
                manifestGroups.map((g) => {
                  const dep = byId.get(g.appId);
                  const kinds = [...new Set(g.objects.map((o) => o.kind))].join(", ");
                  const gurl = (g.objects.find((o) => o.url) || {}).url || "";
                  return (
                    <TableRow key={`${g.appId}|${g.release}|${g.namespace}`}>
                      <TableCell>
                        {dep?.iconDataURL ? (
                          <img
                            src={dep.iconDataURL}
                            alt=""
                            className="mr-2 inline h-6 w-6 rounded-md object-cover align-[-6px]"
                          />
                        ) : null}
                        <strong>{dep?.name || g.appId}</strong>
                        <AccessLink url={gurl} />
                      </TableCell>
                      <TableCell>
                        <span className="rounded-full bg-muted px-2 py-0.5 text-xs">{g.release}</span>
                      </TableCell>
                      <TableCell>
                        <span className="rounded-full bg-muted px-2 py-0.5 text-xs">
                          {g.namespace || "—"}
                        </span>
                      </TableCell>
                      <TableCell className="text-muted-foreground">
                        {g.objects.length} ({kinds})
                      </TableCell>
                      <TableCell>
                        <div className="flex justify-end">
                          {canUninstall ? (
                            <Button
                              variant="destructive"
                              size="sm"
                              onClick={() => askDeleteManifest(g)}
                            >
                              Delete
                            </Button>
                          ) : null}
                        </div>
                      </TableCell>
                    </TableRow>
                  );
                })
              )}
            </TableBody>
          </Table>
        </div>
      </section>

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
              message: errMessage(catalogQuery.error, ""),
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
                          <span className="rounded-full border px-2 py-0.5 text-[11px] font-semibold text-[var(--accent-blue)] uppercase">
                            {String(app.type || "app").toUpperCase()}
                          </span>
                          <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] font-semibold uppercase">
                            {String(app.category || "Unknown").toUpperCase()}
                          </span>
                          <span className="rounded-full bg-muted px-2 py-0.5 text-[11px]">
                            {app.builtIn
                              ? "Built-in"
                              : app.source
                                ? `${t("apps.source.remote")}: ${app.source.replace(/^repo:/, "")}`
                                : "Custom"}
                          </span>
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

      <InstallModal
        app={installApp}
        byId={byId}
        onClose={() => setInstallApp(null)}
        onSubmit={submitInstall}
        submitting={installMutation.isPending}
        onOpenDetail={setDetailAppId}
      />
      <AppDetailModal
        appId={detailAppId}
        byId={byId}
        onClose={() => setDetailAppId(null)}
        onOpenDetail={setDetailAppId}
      />
      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </div>
  );
}

export const AppsTab = memo(AppsTabInner);
