import { useEffect, useMemo, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { api, ApiError } from "@/lib/api";
import { useT } from "@/i18n";
import { Input } from "@/components/ui/input";
import type { CatalogApp } from "@/lib/apps";
import { InstallAppModal, type InstallForm } from "@/features/apps/InstallAppModal";
import {
  buildAppGraph,
  type GraphEdge,
  type GraphNode,
  type InstalledRelease,
  type ManifestGroup,
  type ObjectItem,
} from "@/lib/structure";
import { StructureGraph } from "@/components/StructureGraph";
import { ResourceTree } from "./ResourceTree";

interface AppTreeResponse {
  namespace: string;
  release: string;
  objects: ObjectItem[];
}

/** One tracked manifest/kustomize object (grouped by release in the graph). */
interface ManifestObject {
  appId?: string;
  release?: string;
  namespace?: string;
}

/**
 * Structure tab: app dependency graph for the cluster (installed apps
 * only), drilling into one app's owned Kubernetes objects. Zoomable
 * graph both scopes, Argo-CD-style resource tree, manifest side panel.
 */
export function StructureTab({ refLabel, refreshMs }: { refLabel: string; refreshMs?: number }) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [selected, setSelected] = useState<{ release: string; namespace: string; label: string } | null>(null);
  const [installApp, setInstallApp] = useState<CatalogApp | null>(null);
  const [appSearch, setAppSearch] = useState("");
  const [focusAppId, setFocusAppId] = useState<string | null>(null);
  // Running install job mirrored from the Apps tab pipeline: live logs
  // polled from the app-job status endpoint until the job finishes.
  const [pendingInstall, setPendingInstall] = useState<{ appId: string; label: string } | null>(null);
  const [installLogs, setInstallLogs] = useState("");
  // Poll on the cluster page's Auto-refresh cadence (0 = off).
  const refetchInterval = refreshMs && refreshMs > 0 ? refreshMs : false;

  const catalogQuery = useQuery<CatalogApp[]>({
    queryKey: ["apps"],
    queryFn: () => api.get<CatalogApp[]>("/api/apps"),
  });
  const releasesQuery = useQuery<InstalledRelease[]>({
    queryKey: ["cluster-apps", refLabel],
    queryFn: () => api.get<InstalledRelease[]>(`/api/clusters/${encodeURIComponent(refLabel)}/apps`),
    refetchInterval,
  });
  // Manifest/kustomize apps are tracked by HarborMaster labels, not Helm.
  const manifestsQuery = useQuery<ManifestObject[]>({
    queryKey: ["cluster-manifest-apps", refLabel],
    queryFn: () =>
      api.get<ManifestObject[]>(`/api/clusters/${encodeURIComponent(refLabel)}/apps/manifests`),
    refetchInterval,
  });
  const treeQuery = useQuery<AppTreeResponse>({
    queryKey: ["app-tree", refLabel, selected?.namespace, selected?.release],
    queryFn: () =>
      api.get<AppTreeResponse>(
        `/api/clusters/${encodeURIComponent(refLabel)}/apps/${encodeURIComponent(selected!.namespace)}/${encodeURIComponent(selected!.release)}/tree`,
      ),
    enabled: !!selected,
  });

  const manifestGroups = useMemo(() => {
    const out: ManifestGroup[] = [];
    const seen = new Set<string>();
    for (const o of manifestsQuery.data ?? []) {
      const release = String(o.release ?? "").trim();
      if (!release) continue;
      const key = `${release}|${o.namespace ?? ""}`;
      if (seen.has(key)) continue;
      seen.add(key);
      out.push({ appId: o.appId, release, namespace: o.namespace });
    }
    return out;
  }, [manifestsQuery.data]);

  const graph = useMemo(
    () => buildAppGraph(releasesQuery.data ?? [], catalogQuery.data ?? [], manifestGroups),
    [releasesQuery.data, catalogQuery.data, manifestGroups],
  );

  // The generic graph speaks GraphNode/GraphEdge; keep the app metadata for
  // the drill-down lookup.
  const nodes: GraphNode[] = useMemo(
    () =>
      graph.nodes.map((n) => ({
        id: n.id,
        label: n.label,
        sub: n.kind === "installed" ? `${n.release ?? ""} · ${n.namespace ?? ""}` : n.kind,
        status: n.status,
        iconDataURL: n.iconDataURL,
      })),
    [graph.nodes],
  );
  const edges: GraphEdge[] = useMemo(
    () => graph.edges.map((e) => ({ from: e.from, to: e.to, kind: e.kind })),
    [graph.edges],
  );
  // Search-to-zoom in the app graph: debounce, then focus the best match
  // (exact label/id, then prefix, then substring).
  useEffect(() => {
    const q = appSearch.trim().toLowerCase();
    if (!q) return;
    const timer = window.setTimeout(() => {
      const matches = nodes.filter((n) => `${n.label} ${n.id}`.toLowerCase().includes(q));
      const best =
        matches.find((n) => n.label.toLowerCase() === q || n.id === q) ??
        matches.find((n) => n.label.toLowerCase().startsWith(q) || n.id.startsWith(q)) ??
        matches[0];
      setFocusAppId(best?.id ?? null);
    }, 250);
    return () => window.clearTimeout(timer);
  }, [appSearch, nodes]);

  const catalogById = useMemo(
    () => new Map((catalogQuery.data ?? []).map((a) => [a.id, a])),
    [catalogQuery.data],
  );

  // Missing or catalog-only nodes open the install modal for that app.
  const installMutation = useMutation({
    mutationFn: async ({ app, form }: { app: CatalogApp; form: InstallForm }) =>
      api.post("/api/apps/install", {
        appId: app.id,
        cluster: refLabel,
        namespace: form.namespace,
        release: form.release,
        version: form.version,
        valuesYaml: form.valuesYaml,
        fields: form.fields,
        force: form.force,
        requiresChoice: form.requiresChoice,
      }),
    onSuccess: () => {
      if (installApp) setPendingInstall({ appId: installApp.id, label: installApp.name || installApp.id });
      setInstallApp(null);
      setInstallLogs("");
      void queryClient.invalidateQueries({ queryKey: ["cluster-apps", refLabel] });
      void queryClient.invalidateQueries({ queryKey: ["cluster-manifest-apps", refLabel] });
    },
    onError: (err) => {
      if (err instanceof ApiError && err.status === 409) {
        toast.error(t("structure.install.busy"));
        return;
      }
      toast.error(err instanceof Error ? err.message : String(err));
    },
  });

  // Poll the app-install job while it runs, like the Apps tab does.
  useEffect(() => {
    if (!pendingInstall) return;
    let stop = false;
    const tick = async () => {
      try {
        const status = await api.get<{ state?: string; logs?: string[]; error?: string }>(
          `/api/clusters/${encodeURIComponent(refLabel)}/apps/status`,
        );
        if (stop) return;
        setInstallLogs((status.logs ?? []).join("\n"));
        if (status.state && status.state !== "running") {
          const failed = status.state === "failed";
          if (failed) toast.error(status.error || `${pendingInstall.label}: install failed`);
          else toast.success(`${pendingInstall.label} installed`);
          setPendingInstall(null);
          void queryClient.invalidateQueries({ queryKey: ["cluster-apps", refLabel] });
          void queryClient.invalidateQueries({ queryKey: ["cluster-manifest-apps", refLabel] });
          void queryClient.invalidateQueries({ queryKey: ["app-tree"] });
          return;
        }
      } catch {
        // transient - keep polling
      }
      if (!stop) window.setTimeout(() => void tick(), 2000);
    };
    void tick();
    return () => {
      stop = true;
    };
  }, [pendingInstall, refLabel, queryClient]);

  const selectable = (n: GraphNode) => {
    const app = graph.nodes.find((a) => a.id === n.id);
    if (app?.release && app?.namespace) return true;
    return catalogById.has(n.id);
  };
  const onSelect = (n: GraphNode) => {
    const app = graph.nodes.find((a) => a.id === n.id);
    if (app?.release && app?.namespace) {
      setSelected({ release: app.release, namespace: app.namespace, label: app.label });
      return;
    }
    // Missing/in-catalog dependency: offer the install.
    const target = catalogById.get(n.id);
    if (target) setInstallApp(target);
  };

  return (
    <div className="grid gap-4">
      {selected ? (
        <div className="mb-2">
          <h3 className="mb-2 text-base font-semibold">{selected.label}</h3>
          <p className="text-sm text-muted-foreground">
            {selected.release} · {selected.namespace}
          </p>
        </div>
      ) : (
        <div className="mb-2">
          <h3 className="mb-2 text-base font-semibold">{t("structure.title")}</h3>
          <p className="text-sm text-muted-foreground">{t("structure.subtitle")}</p>
        </div>
      )}

      {selected ? (
        treeQuery.isPending ? (
          <p className="text-sm text-muted-foreground">{t("structure.loading.objects")}</p>
        ) : treeQuery.isError ? (
          <p className="text-sm text-destructive">
            {treeQuery.error instanceof Error ? treeQuery.error.message : String(treeQuery.error)}
          </p>
        ) : (
          <ResourceTree objects={treeQuery.data?.objects ?? []} refLabel={refLabel} onBack={() => setSelected(null)} />
        )
      ) : releasesQuery.isPending ? (
        <p className="text-sm text-muted-foreground">…</p>
      ) : releasesQuery.isError ? (
        <p className="text-sm text-destructive">
          {releasesQuery.error instanceof Error ? releasesQuery.error.message : String(releasesQuery.error)}
        </p>
      ) : (releasesQuery.data ?? []).length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("structure.no.apps")}</p>
      ) : (
        <StructureGraph
          nodes={nodes}
          edges={edges}
          onSelect={onSelect}
          selectable={selectable}
          focusId={appSearch.trim() ? focusAppId : null}
          topRight={
            <Input
              value={appSearch}
              onChange={(e) => setAppSearch(e.target.value)}
              placeholder={t("structure.search.apps")}
              aria-label={t("structure.search.apps")}
              className="w-[240px] bg-card"
            />
          }
        />
      )}

      {pendingInstall ? (
        <div className="rounded-lg border bg-card p-3">
          <div className="mb-2 flex items-center gap-2 text-sm font-semibold">
            <span className="inline-block h-3.5 w-3.5 animate-spin rounded-full border-2 border-current border-t-transparent" />
            {pendingInstall.label}
          </div>
          <pre className="max-h-48 overflow-auto rounded-md bg-[var(--surface-code)] p-2 font-mono text-[11px] leading-relaxed text-slate-300">
            {installLogs || "Waiting for the job…"}
          </pre>
        </div>
      ) : null}

      <InstallAppModal
        app={installApp}
        byId={catalogById}
        onClose={() => setInstallApp(null)}
        onSubmit={(form) => installApp && installMutation.mutate({ app: installApp, form })}
        submitting={installMutation.isPending || pendingInstall?.appId === installApp?.id}
        onOpenDetail={(id) => setInstallApp(catalogById.get(id) ?? null)}
        clusterRef={refLabel}
      />
    </div>
  );
}
