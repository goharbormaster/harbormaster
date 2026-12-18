import { useEffect, useMemo, useState } from "react";
import { Anchor, BookOpen, Package, Plus, Trash2 } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import ReactMarkdown from "react-markdown";
import rehypeRaw from "rehype-raw";
import remarkGfm from "remark-gfm";
import { Button, buttonVariants } from "@/components/ui/button";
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
import { api, ApiError } from "@/lib/api";
import { usePermission, PERMS } from "@/lib/perms";
import type { DrydockInfo, SchemaField } from "@/lib/deploy";
import { ConfirmDialog, type ConfirmOptions } from "@/features/clusters/ConfirmDialog";

/**
 * Drydocks view: searchable plugin card grid in the Apps catalog
 * layout (panel, filter chips, icon-tile cards with badges), README
 * viewer modal, fields modal, upload & install modal
 * (name/binary/README multipart), remove with confirm.
 */
export function DrydocksView() {
  const { t, lang } = useT();
  const queryClient = useQueryClient();
  const [installOpen, setInstallOpen] = useState(false);
  const [readmeName, setReadmeName] = useState<string | null>(null);
  const [fieldsName, setFieldsName] = useState<string | null>(null);
  // Open flags are separate from the selected name: on close the name
  // stays so the exit animation renders the last content instead of an
  // empty panel.
  const [readmeOpen, setReadmeOpen] = useState(false);
  const [fieldsOpen, setFieldsOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<string | null>(null);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);

  const canManage = usePermission(PERMS.drydocksManage);
  const drydocksQuery = useQuery<DrydockInfo[]>({
    queryKey: ["drydocks"],
    queryFn: () => api.get<DrydockInfo[]>("/api/drydocks"),
  });
  const drydocks = drydocksQuery.data ?? [];
  const readmeDrydock = drydocks.find((d) => d.name === readmeName);
  const fieldsDrydock = drydocks.find((d) => d.name === fieldsName);
  // Filter chips (Apps catalog pattern): counts over the full list.
  const filterCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const d of drydocks) {
      if ((d.settingsSchema ?? []).length > 0) counts.set("settings", (counts.get("settings") ?? 0) + 1);
      if ((d.perNodeSchema ?? []).length > 0) counts.set("perNode", (counts.get("perNode") ?? 0) + 1);
      if (d.description) counts.set("readme", (counts.get("readme") ?? 0) + 1);
    }
    return counts;
  }, [drydocks]);

  useEffect(() => {
    if (filter && !filterCounts.has(filter)) setFilter(null);
  }, [filter, filterCounts]);

  const filteredDrydocks = drydocks.filter((d) => {
    if (filter === "settings" && !(d.settingsSchema ?? []).length) return false;
    if (filter === "perNode" && !(d.perNodeSchema ?? []).length) return false;
    if (filter === "readme" && !d.description) return false;
    const q = query.trim().toLowerCase();
    if (!q) return true;
    return [d.name, d.os, d.arch, d.description || ""].join(" ").toLowerCase().includes(q);
  });

  const invalidate = () =>
    void queryClient.invalidateQueries({ queryKey: ["drydocks"] });

  const removeMutation = useMutation({
    mutationFn: async (name: string) =>
      api.del(`/api/drydocks/${encodeURIComponent(name)}`),
    onSuccess: (_data, name) => {
      toast.success(t("drydocks.drydock.removed.name", { name }));
      invalidate();
    },
    onError: (err) =>
      toast.error(
        err instanceof ApiError ? err.body : t("drydocks.failed.to.remove.drydock"),
      ),
  });

  const askRemove = (name: string) => {
    setConfirm({
      title: "Remove Drydock Plugin",
      message: `Remove installed plugin "${name}" from HarborMaster?`,
      confirmText: "Remove Plugin",
      variant: "danger",
      onConfirm: async () => {
        setConfirm(null);
        await removeMutation.mutateAsync(name);
      },
    });
  };

  return (
    <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
      <div className="mb-1 flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-lg font-semibold">{t("drydocks.installed.drydock.plugins")}</h1>
        <div className="flex flex-wrap gap-2">
          <a
            href="/?view=docs&doc=docs/drydocks.md"
            className={buttonVariants({ variant: "outline" })}
          >
            <BookOpen className="mr-1 h-4 w-4" />
            {t("about.documentation")}
          </a>
          {canManage ? (
            <Button onClick={() => setInstallOpen(true)}>
              <Plus className="mr-1 h-4 w-4" />
              {t("drydocks.install.drydock")}
            </Button>
          ) : null}
        </div>
      </div>
      <p className="mb-4 text-sm text-muted-foreground">{t("drydocks.subtitle")}</p>

        <div className="mb-3 max-w-md">
          <Input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("drydocks.searchPlugins")}
            aria-label={t("drydocks.searchPlugins")}
          />
        </div>

        <div className="mb-4 flex flex-wrap gap-2" role="group" aria-label="Filter drydocks">
          <Button size="sm" variant={filter === null ? "default" : "outline"} onClick={() => setFilter(null)}>
            All ({drydocks.length})
          </Button>
          {[
            ["settings", t("drydocks.filterWithSettings")],
            ["perNode", t("drydocks.filterWithPerNode")],
            ["readme", t("drydocks.filterWithReadme")],
          ]
            .filter(([id]) => filterCounts.has(id))
            .map(([id, label]) => (
              <Button
                key={id}
                size="sm"
                variant={filter === id ? "default" : "outline"}
                onClick={() => setFilter(id)}
              >
                {label} ({filterCounts.get(id)})
              </Button>
            ))}
        </div>

      {drydocksQuery.isPending ? (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3" aria-hidden="true">
          {[0, 1, 2].map((i) => (
            <div key={i} className="rounded-lg border p-4">
              <div className="flex items-center gap-3">
                <div className="h-12 w-12 animate-pulse rounded-xl bg-muted" />
                <div className="grid flex-1 gap-2">
                  <div className="h-4 w-1/2 animate-pulse rounded bg-muted" />
                  <div className="h-3 w-1/3 animate-pulse rounded bg-muted" />
                </div>
              </div>
              <div className="mt-3 h-4 w-full animate-pulse rounded bg-muted" />
              <div className="mt-2 h-4 w-2/3 animate-pulse rounded bg-muted" />
            </div>
          ))}
        </div>
      ) : drydocks.length === 0 ? (
        <div className="grid justify-items-center gap-3 rounded-xl border border-dashed px-4 py-10 text-center">
          <span className="flex h-12 w-12 items-center justify-center rounded-full bg-accent">
            <Package className="h-5 w-5 text-muted-foreground" />
          </span>
          <p className="max-w-md text-sm text-muted-foreground">
            No drydock plugins found for the current OS/Arch. Click{" "}
            <strong>{t("drydocks.install.drydock")}</strong> to upload a compiled plugin binary.
          </p>
          {canManage ? (
            <Button onClick={() => setInstallOpen(true)}>
              <Plus className="mr-1 h-4 w-4" />
              {t("drydocks.install.drydock")}
            </Button>
          ) : null}
        </div>
      ) : filteredDrydocks.length === 0 ? (
        <p className="rounded-xl border border-dashed px-4 py-8 text-center text-sm text-muted-foreground">
          {t("drydocks.noResults")}
        </p>
      ) : (
        <div className="hm-stagger grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {filteredDrydocks.map((d) => {
            const sizeMB = ((d.sizeBytes || 0) / (1024 * 1024)).toFixed(2);
            const rawFirstLine = d.description
              ? d.description.split("\n")[0].replace(/^#+\s*/, "")
              : "—";
            const connFields = Array.isArray(d.connSchema) ? d.connSchema : [];
            const additionalFields = Array.isArray(d.additionalSchema)
              ? d.additionalSchema
              : [];
            const perNodeFields = Array.isArray(d.perNodeSchema) ? d.perNodeSchema : [];
            const settingsFields = Array.isArray(d.settingsSchema) ? d.settingsSchema : [];
            const allFields = [
              ...connFields,
              ...additionalFields,
              ...perNodeFields,
              ...settingsFields,
            ];
            return (
              <div
                key={d.name}
                className="flex flex-col justify-between gap-3 rounded-lg border bg-card p-4"
              >
                <div>
                  <div className="mb-2.5 flex items-center gap-3">
                    <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-xl border border-border bg-muted">
                      <Anchor className="h-6 w-6" />
                    </span>
                    <div className="min-w-0">
                      <div className="truncate text-base font-bold">{d.name}</div>
                      <div className="mt-1 flex flex-wrap gap-1.5">
                        <span className="rounded-full border border-[color-mix(in_oklch,var(--accent-blue)_40%,transparent)] bg-[color-mix(in_oklch,var(--accent-blue)_12%,transparent)] px-2 py-0.5 text-[11px] font-semibold text-[var(--accent-blue)] uppercase">
                          {d.os}/{d.arch}
                        </span>
                        <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] font-semibold uppercase">
                          {t("drydocks.fields.count", { count: allFields.length })}
                        </span>
                      </div>
                    </div>
                  </div>
                  <p className="line-clamp-2 text-sm text-muted-foreground">{rawFirstLine}</p>
                  {connFields.length > 0 ? (
                    <div className="mt-2 flex flex-wrap gap-1">
                      {connFields.slice(0, 4).map((f) => (
                        <code
                          key={f.key}
                          className="rounded bg-[var(--surface-dark)] px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground"
                        >
                          {f.key}
                        </code>
                      ))}
                      {connFields.length > 4 ? (
                        <span className="rounded bg-[var(--surface-dark)] px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground">
                          +{connFields.length - 4}
                        </span>
                      ) : null}
                    </div>
                  ) : null}
                </div>
                <div className="flex items-center justify-between gap-2 border-t pt-2.5">
                  <span className="text-xs text-muted-foreground">{sizeMB} MB</span>
                  <div className="flex items-center gap-2">
                    {allFields.length > 0 ? (
                      <Button
                        variant="outline"
                        size="sm"
                        title={t("drydocks.fields.showDetails")}
                        onClick={() => {
                          setFieldsName(d.name);
                          setFieldsOpen(true);
                        }}
                      >
                        {t("drydocks.fields.count", { count: allFields.length })}
                      </Button>
                    ) : null}
                    {d.description ? (
                      <Button variant="outline" size="sm" onClick={() => {
                        setReadmeName(d.name);
                        setReadmeOpen(true);
                      }}>
                        README
                      </Button>
                    ) : null}
                    {canManage ? (
                      <Button variant="destructive" size="sm" onClick={() => askRemove(d.name)}>
                        <Trash2 className="mr-1 h-3.5 w-3.5" />
                        Remove
                      </Button>
                    ) : null}
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}

      <InstallDrydockModal
        open={installOpen}
        onClose={() => setInstallOpen(false)}
        onInstalled={invalidate}
      />

      <Dialog
        open={readmeOpen}
        onOpenChange={(next) => {
          if (!next) setReadmeOpen(false);
        }}
      >
        <DialogContent key={readmeName ?? "none"} className="max-h-[90vh] max-w-3xl overflow-y-auto sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle>{readmeDrydock ? `${readmeDrydock.name} — Documentation` : ""}</DialogTitle>
          </DialogHeader>
          <div className="markdown-body text-sm">
            {readmeDrydock?.description ? (
              <ReactMarkdown remarkPlugins={[remarkGfm]} rehypePlugins={[rehypeRaw]}>
                {readmeDrydock.description}
              </ReactMarkdown>
            ) : null}
          </div>
        </DialogContent>
      </Dialog>

      <Dialog
        open={fieldsOpen}
        onOpenChange={(next) => {
          if (!next) setFieldsOpen(false);
        }}
      >
        <DialogContent key={fieldsName ?? "none"} className="max-h-[90vh] max-w-2xl overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>
              {fieldsDrydock ? `${fieldsDrydock.name} — ${t("drydocks.fields.title")}` : ""}
            </DialogTitle>
          </DialogHeader>
          {fieldsDrydock ? <DrydockFieldsInfo drydock={fieldsDrydock} lang={lang} /> : null}
        </DialogContent>
      </Dialog>

      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </main>
  );
}

/** Grouped, read-only listing of every schema field a plugin declares. */
function DrydockFieldsInfo({ drydock, lang }: { drydock: DrydockInfo; lang: string }) {
  const { t } = useT();
  const groups: { title: string; fields: SchemaField[] }[] = [
    { title: t("drydocks.fields.connection"), fields: drydock.connSchema ?? [] },
    { title: t("drydocks.fields.additional"), fields: drydock.additionalSchema ?? [] },
    { title: t("drydocks.fields.perNode"), fields: drydock.perNodeSchema ?? [] },
    { title: t("drydocks.fields.settings"), fields: drydock.settingsSchema ?? [] },
  ].filter((g) => g.fields.length > 0);

  if (groups.length === 0) {
    return <p className="text-sm text-muted-foreground">{t("drydocks.fields.noFields")}</p>;
  }

  return (
    <div className="grid gap-4">
      {groups.map((g) => (
        <section key={g.title}>
          <h3 className="mb-2 text-sm font-semibold">
            {g.title} <span className="text-muted-foreground">({g.fields.length})</span>
          </h3>
          <div className="grid gap-2">
            {g.fields.map((f) => {
              const label = f.labels?.[lang] || f.label || f.key;
              const options = (f.options ?? [])
                .map((o) => (typeof o === "string" ? o : o.label || o.value || ""))
                .filter(Boolean);
              const def =
                f.default === undefined || f.default === "" || f.default === null
                  ? null
                  : String(f.default);
              return (
                <div key={f.key} className="rounded-md border px-3 py-2">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <code className="font-mono text-xs font-semibold">{f.key}</code>
                    <span className="text-sm">{label}</span>
                    {f.type ? (
                      <span className="rounded-full bg-accent px-1.5 py-px text-[10px] font-semibold text-accent-foreground">
                        {f.type}
                      </span>
                    ) : null}
                    {f.required ? (
                      <span className="rounded-full border border-[color-mix(in_oklch,var(--warn)_45%,transparent)] bg-[color-mix(in_oklch,var(--warn)_18%,transparent)] px-1.5 py-px text-[10px] font-semibold text-[var(--warn)]">
                        {t("drydocks.fields.required")}
                      </span>
                    ) : null}
                    {f.target ? (
                      <span className="rounded-full bg-accent px-1.5 py-px text-[10px] font-semibold text-accent-foreground">
                        {f.target}
                      </span>
                    ) : null}
                  </div>
                  {def || f.placeholder || options.length > 0 ? (
                    <div className="mt-1 grid gap-0.5 text-xs text-muted-foreground">
                      {def ? (
                        <p>
                          {t("drydocks.fields.default")}: <code className="font-mono">{def}</code>
                        </p>
                      ) : null}
                      {f.placeholder ? (
                        <p>
                          {t("drydocks.fields.placeholder")}:{" "}
                          <code className="font-mono">{f.placeholder}</code>
                        </p>
                      ) : null}
                      {options.length > 0 ? (
                        <p>
                          {t("drydocks.fields.options")}: {options.join(", ")}
                        </p>
                      ) : null}
                    </div>
                  ) : null}
                </div>
              );
            })}
          </div>
        </section>
      ))}
    </div>
  );
}

function InstallDrydockModal({
  open,
  onClose,
  onInstalled,
}: {
  open: boolean;
  onClose: () => void;
  onInstalled: () => void;
}) {
  const { t } = useT();
  const [name, setName] = useState("");
  const [binary, setBinary] = useState<File | null>(null);
  const [readme, setReadme] = useState<File | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  const reset = () => {
    setName("");
    setBinary(null);
    setReadme(null);
    setError(null);
    setSubmitting(false);
  };

  const onSubmit = async () => {
    if (!binary) return;
    setError(null);
    setSubmitting(true);
    try {
      const formData = new FormData();
      formData.append("name", name.trim());
      formData.append("binary", binary);
      if (readme) formData.append("readme", readme);
      await api.postForm("/api/drydocks", formData);
      toast.success(t("drydocks.drydock.plugin.installed.successfully"));
      reset();
      onClose();
      onInstalled();
    } catch (err) {
      setError(err instanceof ApiError ? err.body : "Failed to validate and install drydock");
    } finally {
      setSubmitting(false);
    }
  };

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
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>{t("drydocks.install.drydock.plugin")}</DialogTitle>
        </DialogHeader>
        <div className="grid gap-3">
          {error ? (
            <p className="rounded-md border border-destructive/50 bg-destructive/10 px-3 py-2 text-sm text-destructive">
              {error}
            </p>
          ) : null}
          <div className="grid gap-1.5">
            <Label>{t("drydocks.plugin.name.optional.defaults.to.filename")}</Label>
            <Input
              value={name}
              placeholder={t("drydocks.install.name.placeholder")}
              aria-label={t("drydocks.plugin.name.optional.defaults.to.filename")}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("drydocks.compiled.plugin.binary")}</Label>
            <Input
              type="file"
              accept=".hdp,.exe"
              aria-label={t("drydocks.compiled.plugin.binary")}
              onChange={(e) => setBinary(e.target.files?.[0] ?? null)}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("drydocks.documentation.file.readme.md.optional")}</Label>
            <Input
              type="file"
              accept=".md,text/markdown"
              aria-label={t("drydocks.documentation.file.readme.md.optional")}
              onChange={(e) => setReadme(e.target.files?.[0] ?? null)}
            />
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => { reset(); onClose(); }}>
            {t("settings.cancel")}
          </Button>
          <Button disabled={submitting || !binary} onClick={() => void onSubmit()}>
            {submitting ? "Validating & Installing..." : t("common.upload.install")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
