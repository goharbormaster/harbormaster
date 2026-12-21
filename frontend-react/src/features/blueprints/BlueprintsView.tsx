import { useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import yaml from "yaml";
import { toast } from "sonner";
import { Boxes, Download, Eye, Pencil, Play, Plus, Trash2, Upload } from "lucide-react";
import { api } from "@/lib/api";
import { useT } from "@/i18n";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { BlueprintEditor } from "./BlueprintEditor";
import type { ClusterBlueprint } from "@/lib/blueprints";
import type { CatalogApp } from "@/lib/apps";
import { PERMS, usePermission } from "@/lib/perms";

/**
 * Cluster blueprints: saved, reusable cluster specs. "Create cluster"
 * prefills the create form (review-first - it never deploys directly).
 * The editor has clickable fields mirroring the create-cluster view.
 */
export function BlueprintsView({ onUse }: { onUse: (bp: ClusterBlueprint) => void }) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const canWrite = usePermission(PERMS.blueprintsWrite);
  const query = useQuery<ClusterBlueprint[]>({
    queryKey: ["blueprints"],
    queryFn: () => api.get<ClusterBlueprint[]>("/api/blueprints"),
  });
  // Catalog names for the apps a blueprint will install.
  const appsQuery = useQuery<CatalogApp[]>({
    queryKey: ["apps"],
    queryFn: () => api.get<CatalogApp[]>("/api/apps"),
  });
  const appName = (id: string) =>
    (appsQuery.data ?? []).find((a) => a.id === id)?.name ?? id;

  const [open, setOpen] = useState(false);
  const [readOnly, setReadOnly] = useState(false);
  const [editing, setEditing] = useState<ClusterBlueprint | null>(null);
  const fileRef = useRef<HTMLInputElement>(null);

  const startNew = () => {
    setEditing(null);
    setReadOnly(false);
    setOpen(true);
  };
  const startEdit = (bp: ClusterBlueprint) => {
    setEditing(bp);
    setReadOnly(false);
    setOpen(true);
  };
  const startView = (bp: ClusterBlueprint) => {
    setEditing(bp);
    setReadOnly(true);
    setOpen(true);
  };

  const remove = useMutation({
    mutationFn: (id: string) => api.del(`/api/blueprints/${encodeURIComponent(id)}`),
    onSuccess: () => {
      toast.success(t("blueprints.deleted"));
      void queryClient.invalidateQueries({ queryKey: ["blueprints"] });
    },
    onError: (err) => toast.error(String(err)),
  });

  // YAML import: parse the file locally and create it through the API.
  const importFile = useMutation({
    mutationFn: async (file: File) => {
      const text = await file.text();
      let parsed: unknown;
      try {
        parsed = yaml.parse(text);
      } catch (err) {
        throw new Error(`${t("blueprints.invalid.yaml")} ${String(err)}`);
      }
      if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) {
        throw new Error(t("blueprints.invalid.yaml"));
      }
      return api.post("/api/blueprints", parsed);
    },
    onSuccess: () => {
      toast.success(t("blueprints.imported"));
      void queryClient.invalidateQueries({ queryKey: ["blueprints"] });
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : String(err)),
  });

  const list = query.data ?? [];

  const exportYaml = (bp: ClusterBlueprint) => {
    const slug =
      bp.name
        .trim()
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, "-")
        .replace(/^-|-$/g, "") || "blueprint";
    const blob = new Blob([yaml.stringify(bp)], { type: "text/yaml" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `${slug}.blueprint.yaml`;
    a.click();
    URL.revokeObjectURL(url);
  };

  const badges = (bp: ClusterBlueprint) => {
    const prov = ((bp.cluster?.provision ?? bp.cluster?.Provision) ?? {}) as Record<string, unknown>;
    return [bp.platform, bp.cluster?.clusterName, prov.CNI, prov.CRI, prov.CSI]
      .map((v) => String(v ?? "").trim())
      .filter(Boolean);
  };

  return (
    <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
      <div className="mb-1 flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-lg font-semibold">{t("blueprints.title")}</h1>
        <div className="flex flex-wrap gap-2">
          {canWrite ? (
            <Button variant="outline" onClick={() => fileRef.current?.click()}>
              <Upload className="mr-1 h-4 w-4" />
              {t("blueprints.import")}
            </Button>
          ) : null}
          {canWrite ? (
            <Button onClick={startNew}>
              <Plus className="mr-1 h-4 w-4" />
              {t("blueprints.new")}
            </Button>
          ) : null}
        </div>
      </div>
      <p className="mb-4 text-sm text-muted-foreground">{t("blueprints.subtitle")}</p>
      <input
        ref={fileRef}
        type="file"
        accept=".yaml,.yml,.json"
        className="hidden"
        aria-label={t("blueprints.import")}
        onChange={(e) => {
          const file = e.target.files?.[0];
          if (file) importFile.mutate(file);
          e.target.value = "";
        }}
      />

      {query.isLoading ? (
        <p className="text-sm text-muted-foreground">{t("blueprints.loading")}</p>
      ) : list.length === 0 ? (
        <Card>
          <CardContent className="py-10 text-center text-sm text-muted-foreground">
            {t("blueprints.empty")}
          </CardContent>
        </Card>
      ) : (
        <div className="hm-stagger grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {list.map((bp) => (
            <Card key={bp.id} className="flex flex-col">
              <CardHeader className="pb-2">
                <CardTitle className="flex items-center gap-2 text-base">
                  <Boxes className="h-4 w-4 shrink-0 text-muted-foreground" />
                  <span className="truncate">{bp.name}</span>
                  {bp.builtIn ? (
                    <span className="rounded bg-primary/10 px-1.5 py-0.5 text-[11px] font-normal text-primary">
                      {t("blueprints.builtin")}
                    </span>
                  ) : null}
                </CardTitle>
              </CardHeader>
              <CardContent className="flex flex-1 flex-col gap-2">
                {bp.description ? (
                  <p className="text-sm text-muted-foreground">{bp.description}</p>
                ) : null}
                <div className="flex flex-wrap gap-1.5">
                  {badges(bp).map((b) => (
                    <span key={b} className="rounded bg-muted px-1.5 py-0.5 text-xs text-muted-foreground">
                      {b}
                    </span>
                  ))}
                </div>
                {bp.apps?.length ? (
                  <div className="flex flex-wrap gap-1.5">
                    {bp.apps.map((a) => (
                      <span
                        key={a.appId}
                        className="rounded-full border border-border px-1.5 py-0.5 text-[11px] text-muted-foreground"
                      >
                        {appName(a.appId)}
                      </span>
                    ))}
                  </div>
                ) : null}
                <div className="mt-auto flex flex-wrap gap-2 pt-2">
                  <Button size="sm" onClick={() => onUse(bp)}>
                    <Play className="mr-1 h-3.5 w-3.5" />
                    {t("blueprints.use")}
                  </Button>
                  <Button size="sm" variant="outline" onClick={() => startView(bp)}>
                    <Eye className="mr-1 h-3.5 w-3.5" />
                    {t("blueprints.view")}
                  </Button>
                  {canWrite && !bp.builtIn ? (
                    <Button size="sm" variant="outline" onClick={() => startEdit(bp)}>
                      <Pencil className="mr-1 h-3.5 w-3.5" />
                      {t("blueprints.edit")}
                    </Button>
                  ) : null}
                  <Button size="sm" variant="outline" onClick={() => exportYaml(bp)}>
                    <Download className="mr-1 h-3.5 w-3.5" />
                    {t("blueprints.export")}
                  </Button>
                  {canWrite && !bp.builtIn ? (
                    <Button
                      size="sm"
                      variant="ghost"
                      className="text-destructive"
                      aria-label={t("blueprints.delete")}
                      onClick={() => {
                        if (window.confirm(t("blueprints.delete.confirm", { name: bp.name }))) {
                          remove.mutate(bp.id);
                        }
                      }}
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </Button>
                  ) : null}
                </div>
              </CardContent>
            </Card>
          ))}
        </div>
      )}

      <BlueprintEditor open={open} initial={editing} readOnly={readOnly} onClose={() => setOpen(false)} />
    </main>
  );
}
