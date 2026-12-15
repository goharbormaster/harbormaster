import { useEffect, useMemo, useRef, useState } from "react";
import { Package, Trash2, Upload } from "lucide-react";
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
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { usePermission, PERMS } from "@/lib/perms";
import {
  appMatchesSearch,
  appsById,
  type CatalogApp,
} from "@/lib/apps";
import { ConfirmDialog, type ConfirmOptions } from "@/features/clusters/ConfirmDialog";
import { AppDetailModal, RequirementsList } from "@/features/inspector/AppsTab";

function isYamlFile(fileName: string): boolean {
  const lower = fileName.toLowerCase();
  return lower.endsWith(".yaml") || lower.endsWith(".yml");
}

/**
 * Applications catalog view (legacy js/apps/apps.js parity):
 * searchable catalog grid, app detail modal (README + requirements
 * links), delete for custom apps, and the upload modal (.tgz
 * bundle or app.yaml + optional README/icon).
 */
export function AppsCatalogView() {
  const { t } = useT();
  const canCatalog = usePermission(PERMS.appsCatalog);
  const queryClient = useQueryClient();
  const [search, setSearch] = useState("");
  const [category, setCategory] = useState<string | null>(null);

  const [detailId, setDetailId] = useState<string | null>(null);
  const [uploadOpen, setUploadOpen] = useState(false);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);

  const catalogQuery = useQuery<CatalogApp[]>({
    queryKey: ["apps"],
    queryFn: () => api.get<CatalogApp[]>("/api/apps"),
  });
  const catalog = catalogQuery.data ?? [];
  const byId = useMemo(() => appsById(catalog), [catalog]);

  // Category filter (same pattern as the cluster Apps tab):
  // counts over the full catalog, selection resets when the
  // category disappears (e.g. after deleting its last app).
  const categoryCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const a of catalog) {
      const cat = String(a.category || "").trim();
      if (cat) counts.set(cat, (counts.get(cat) || 0) + 1);
    }
    return counts;
  }, [catalog]);

  useEffect(() => {
    if (category && !categoryCounts.has(category)) setCategory(null);
  }, [category, categoryCounts]);

  const filtered = catalog.filter(
    (a) =>
      (!category || String(a.category || "").trim() === category) &&
      appMatchesSearch(a, search),
  );

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ["apps"] });

  const deleteMutation = useMutation({
    mutationFn: async (appId: string) =>
      api.del(`/api/apps/${encodeURIComponent(appId)}`),
    onSuccess: (_data, appId) => {
      const appObj = byId.get(appId);
      toast.success(t("apps.deleted.name", { name: appObj?.name || appId }));
      invalidate();
    },
    onError: (err) => {
      console.error("Delete app failed:", err);
    },
  });

  const askDelete = (app: CatalogApp) => {
    const displayName = app.name || app.id;
    setConfirm({
      title: t("apps.delete.application"),
      message: t("apps.remove.custom.application.from.harbormaster.name", { name: displayName }),
      confirmText: t("apps.delete"),
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        await deleteMutation.mutateAsync(app.id);
      },
    });
  };

  return (
    <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
      <div className="rounded-lg border bg-card p-5">
        <div className="mb-4 flex flex-wrap items-start justify-between gap-2">
          <div>
            <h1 className="text-lg font-semibold">{t("common.applications.add.ons")}</h1>
            <span className="text-sm text-muted-foreground">
              Built-in and installed platform components, Helm charts, Kustomize overlays, and
              packaged <code>.tgz</code> apps
            </span>
          </div>
          {canCatalog ? (
          <Button onClick={() => setUploadOpen(true)}>
            <Upload className="mr-1 h-4 w-4" />
            {t("apps.upload.app")}
          </Button>
          ) : null}
        </div>

        <div className="mb-3 max-w-md">
          <Input
            type="search"
            value={search}
            placeholder={t("apps.search.apps")}
            aria-label={t("apps.search.apps")}
            onChange={(e) => setSearch(e.target.value)}
          />
        </div>

        <div className="mb-4 flex flex-wrap gap-2" role="group" aria-label="Filter applications by category">
          <Button
            size="sm"
            variant={category === null ? "default" : "outline"}
            onClick={() => setCategory(null)}
          >
            All ({catalog.length})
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
          <p className="text-sm text-muted-foreground">{t("apps.loading.applications")}</p>
        ) : catalogQuery.isError ? (
          <p className="text-sm text-destructive">
            {t("apps.failed.to.load.apps.message", {
              message: catalogQuery.error instanceof Error ? catalogQuery.error.message : "",
            })}
          </p>
        ) : filtered.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {search.trim() || !category
              ? t("apps.no.applications.found")
              : "No applications found in this category."}
          </p>
        ) : (
          <div className="hm-stagger grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
            {filtered.map((app) => (
              <div
                key={app.id}
                className="flex flex-col justify-between gap-3 rounded-lg border bg-card p-4"
              >
                <div>
                  <div className="mb-2.5 flex items-center gap-3">
                    {app.iconDataURL ? (
                      <img
                        src={app.iconDataURL}
                        alt={app.name}
                        className="h-12 w-12 rounded-xl border border-border bg-muted object-cover"
                      />
                    ) : (
                      <span className="flex h-12 w-12 items-center justify-center rounded-xl border border-border bg-muted">
                        <Package className="h-6 w-6" />
                      </span>
                    )}
                    <div>
                      <div className="text-base font-bold">{app.name}</div>
                      <div className="mt-1 flex flex-wrap gap-1.5">
                        <span className="rounded-full border border-[color-mix(in_oklch,var(--accent-blue)_40%,transparent)] bg-[color-mix(in_oklch,var(--accent-blue)_12%,transparent)] px-2 py-0.5 text-[11px] font-semibold text-[var(--accent-blue)] uppercase">
                          {String(app.type || "").toUpperCase()}
                        </span>
                        <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] font-semibold uppercase">
                          {String(app.category || "").toUpperCase()}
                        </span>
                        <span className="rounded-full bg-muted px-2 py-0.5 text-[11px]">
                          {app.builtIn
                            ? "Built-in"
                            : app.source
                              ? `${t("apps.source.remote")}: ${app.source.replace(/^repo:/, "")}`
                              : "Custom App"}
                        </span>
                      </div>
                    </div>
                  </div>
                  <p className="text-sm text-muted-foreground">{app.description || ""}</p>
                  <div className="mt-2">
                    <RequirementsList app={app} byId={byId} onOpenDetail={setDetailId} />
                  </div>
                </div>
                <div className="flex items-center justify-between gap-2 border-t pt-2.5">
                  <span className="text-xs text-muted-foreground">{app.version || ""}</span>
                  <div className="flex items-center gap-2">
                    <Button variant="outline" size="sm" onClick={() => setDetailId(app.id)}>
                      {t("apps.view.readme")}
                    </Button>
                    {!app.builtIn && canCatalog ? (
                      <Button
                        variant="destructive"
                        size="sm"
                        onClick={() => askDelete(app)}
                      >
                        <Trash2 className="mr-1 h-3.5 w-3.5" />
                        {t("apps.delete")}
                      </Button>
                    ) : null}
                  </div>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      <UploadAppModal open={uploadOpen} onClose={() => setUploadOpen(false)} onUploaded={invalidate} />
      <AppDetailModal
        appId={detailId}
        byId={byId}
        onClose={() => setDetailId(null)}
        onOpenDetail={setDetailId}
      />
      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </main>
  );
}

function UploadAppModal({
  open,
  onClose,
  onUploaded,
}: {
  open: boolean;
  onClose: () => void;
  onUploaded: () => void;
}) {
  const { t } = useT();
  const [name, setName] = useState("");
  const [mainFile, setMainFile] = useState<File | null>(null);
  const [readmeFile, setReadmeFile] = useState<File | null>(null);
  const [iconFile, setIconFile] = useState<File | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const mainRef = useRef<HTMLInputElement>(null);
  const readmeRef = useRef<HTMLInputElement>(null);
  const iconRef = useRef<HTMLInputElement>(null);

  const yaml = mainFile ? isYamlFile(mainFile.name) : false;

  const reset = () => {
    setName("");
    setMainFile(null);
    setReadmeFile(null);
    setIconFile(null);
    setSubmitting(false);
  };

  const onMainFile = (file: File | undefined) => {
    if (!file) return;
    setMainFile(file);
    if (!name.trim() && !isYamlFile(file.name)) {
      setName(file.name.replace(/\.(tar\.gz|tgz)$/i, ""));
    }
  };

  const onSubmit = async () => {
    if (!mainFile) {
      toast.warning("Please select a .tgz or app.yaml file");
      return;
    }
    if (yaml && !name.trim()) {
      toast.warning("App Name is required when uploading app.yaml");
      return;
    }
    const formData = new FormData();
    formData.append("name", name.trim());
    formData.append("file", mainFile);
    if (yaml) {
      if (readmeFile) formData.append("readme", readmeFile);
      if (iconFile) formData.append("icon", iconFile);
    }
    setSubmitting(true);
    try {
      const data = await api.postForm<{ name?: string }>("/api/apps/upload", formData);
      toast.success(t("apps.uploaded.name", { name: data?.name || name.trim() }));
      reset();
      onClose();
      onUploaded();
    } catch (err) {
      console.error("Upload failed:", err);
    } finally {
      setSubmitting(false);
    }
  };

  const fileRow = (
    label: string,
    file: File | null,
    placeholder: string,
    trigger: () => void,
    onPick: (f: File | undefined) => void,
    accept: string,
    inputRef: React.RefObject<HTMLInputElement | null>,
  ) => (
    <div className="grid gap-1.5">
      <Label>{label}</Label>
      <div className="flex items-center gap-2">
        <Input
          readOnly
          value={file?.name || ""}
          placeholder={placeholder}
          aria-label={label}
          className="cursor-pointer"
          onClick={trigger}
        />
        <Button type="button" variant="outline" className="shrink-0" onClick={trigger}>
          {t("apps.browse")}
        </Button>
        <input
          ref={inputRef}
          type="file"
          accept={accept}
          className="hidden"
          aria-hidden="true"
          tabIndex={-1}
          onChange={(e) => {
            onPick(e.target.files?.[0]);
            e.target.value = "";
          }}
        />
      </div>
    </div>
  );

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) {
          reset();
          onClose();
        }
      }}
    >
      <DialogContent className="max-w-xl">
        <DialogHeader>
          <DialogTitle>{t("apps.upload.application")}</DialogTitle>
        </DialogHeader>
        <div className="grid gap-3.5">
          <div className="grid gap-1.5">
            <Label>{t("apps.app.name")}</Label>
            <Input
              value={name}
              placeholder="my-awesome-app"
              aria-label={t("apps.app.name")}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          {fileRow(
            t("apps.upload.path.tgz.tar.gz.or"),
            mainFile,
            t("common.no.file.selected"),
            () => mainRef.current?.click(),
            onMainFile,
            ".tgz,.tar.gz,.yaml,.yml",
            mainRef,
          )}
          {yaml ? (
            <div className="grid gap-3.5 border-t pt-3.5">
              {fileRow(
                t("apps.upload.readme.md.optional"),
                readmeFile,
                t("common.select.readme.md"),
                () => readmeRef.current?.click(),
                (f) => setReadmeFile(f ?? null),
                ".md,text/markdown,text/plain",
                readmeRef,
              )}
              {fileRow(
                t("apps.upload.icon.png.optional.512.512"),
                iconFile,
                t("common.select.icon.png.jpg.svg"),
                () => iconRef.current?.click(),
                (f) => setIconFile(f ?? null),
                "image/png,image/jpeg,image/webp,image/svg+xml",
                iconRef,
              )}
            </div>
          ) : null}
        </div>
        <DialogFooter>
          <Button
            variant="outline"
            onClick={() => {
              reset();
              onClose();
            }}
          >
            {t("settings.cancel")}
          </Button>
          <Button disabled={submitting} onClick={() => void onSubmit()}>
            <Upload className="mr-1 h-4 w-4" />
            {submitting ? "Uploading..." : t("apps.upload")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
