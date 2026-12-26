import { useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Layers, Package, Upload } from "lucide-react";
import ReactMarkdown from "react-markdown";
import rehypeRaw from "rehype-raw";
import remarkGfm from "remark-gfm";
import { UNSAFE_MD_ELEMENTS } from "@/lib/markdown";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { usePermission, PERMS } from "@/lib/perms";
import { toast } from "sonner";
import { EmptyState } from "@/components/EmptyState";
import { BundleCard } from "./BundleCard";
import { useT } from "@/i18n";
import { AppDetailModal } from "@/features/inspector/AppsTab";
import { appsById, type CatalogApp } from "@/lib/apps";
import { api } from "@/lib/api";
import type { AppBundle } from "@/lib/bundles";
import { errText } from "@/lib/errors";
import { CARD_GRID } from "@/lib/styles";

/**
 * Bundles view: the built-in app bundles (curated app sets with a resolved
 * install order). The Info dialog mirrors an app's detail card - icon/name/
 * version header, the resolved app list and the markdown readme.
 */
export function BundlesView() {
  const { t } = useT();
  const [search, setSearch] = useState("");
  const [selected, setSelected] = useState<string | null>(null);
  const [detailAppId, setDetailAppId] = useState<string | null>(null);
  const [source, setSource] = useState<string | null>(null);
  const fileRef = useRef<HTMLInputElement>(null);
  const queryClient = useQueryClient();
  const canUpload = usePermission(PERMS.appsCatalog);
  const uploadMutation = useMutation({
    mutationFn: async (file: File) => {
      const data = new FormData();
      data.append("file", file);
      return api.postForm("/api/bundles", data);
    },
    onSuccess: () => {
      toast.success(t("bundles.uploaded"));
      void queryClient.invalidateQueries({ queryKey: ["bundles"] });
    },
    onError: (err) => toast.error(errText(err)),
  });
  const query = useQuery<{ bundles?: AppBundle[] }>({
    queryKey: ["bundles"],
    queryFn: () => api.get<{ bundles?: AppBundle[] }>("/api/bundles"),
  });
  const bundles = query.data?.bundles ?? [];
  const catalogQuery = useQuery<CatalogApp[]>({
    queryKey: ["apps"],
    queryFn: () => api.get<CatalogApp[]>("/api/apps"),
  });
  const byId = useMemo(() => appsById(catalogQuery.data ?? []), [catalogQuery.data]);
  /** First catalog alternative of an "a|b" entry. */
  const alternativeFor = (id: string): string | undefined => {
    const parts = id.split("|").map((x) => x.trim());
    return parts.find((x) => byId.has(x)) ?? parts[0];
  };
  const q = search.trim().toLowerCase();
  const filtered = bundles
    .filter((b) => !source || b.source === source)
    .filter((b) => !q || `${b.id} ${b.name} ${b.description ?? ""}`.toLowerCase().includes(q));
  const active = bundles.find((b) => b.id === selected) ?? null;

  return (
    <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
      <div className="mb-1 flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-lg font-semibold">{t("bundles.title")}</h1>
        {canUpload ? (
          <>
            <input
              ref={fileRef}
              type="file"
              accept=".yaml,.yml,text/yaml,application/x-yaml"
              className="hidden"
              aria-label={t("bundles.upload")}
              onChange={(e) => {
                const file = e.target.files?.[0];
                if (file) uploadMutation.mutate(file);
                e.target.value = "";
              }}
            />
            <Button disabled={uploadMutation.isPending} onClick={() => fileRef.current?.click()}>
              <Upload className="mr-1 h-4 w-4" />
              {t("bundles.upload")}
            </Button>
          </>
        ) : null}
      </div>
      <p className="mb-4 text-sm text-muted-foreground">{t("bundles.subtitle")}</p>
      <div className="mb-4 flex flex-wrap items-center gap-2">
        <Input
          type="search"
          value={search}
          placeholder={t("bundles.search")}
          aria-label={t("bundles.search")}
          className="max-w-md"
          onChange={(e) => setSearch(e.target.value)}
        />
      </div>
      <div className="mb-4 flex flex-wrap gap-2" role="group" aria-label={t("bundles.title")}>
        <Button size="sm" variant={source === null ? "default" : "outline"} onClick={() => setSource(null)}>
          {t("common.all")} ({bundles.length})
        </Button>
        <Button
          size="sm"
          variant={source === "builtin" ? "default" : "outline"}
          onClick={() => setSource("builtin")}
        >
          {t("bundles.filter.builtin")} ({bundles.filter((b) => b.source === "builtin").length})
        </Button>
        <Button
          size="sm"
          variant={source === "uploaded" ? "default" : "outline"}
          onClick={() => setSource("uploaded")}
        >
          {t("bundles.filter.uploaded")} ({bundles.filter((b) => b.source === "uploaded").length})
        </Button>
        <Button
          size="sm"
          variant={source === "repository" ? "default" : "outline"}
          onClick={() => setSource("repository")}
        >
          {t("bundles.filter.repository")} (
          {bundles.filter((b) => b.source === "repository").length})
        </Button>
      </div>

      {query.isPending ? (
        <p className="text-sm text-muted-foreground">…</p>
      ) : query.isError ? (
        <p className="text-sm text-destructive">{errText(query.error)}</p>
      ) : bundles.length === 0 ? (
        <EmptyState icon={Layers}>{t("bundles.empty")}</EmptyState>
      ) : filtered.length === 0 ? (
        <p className="rounded-xl border border-dashed px-4 py-8 text-center text-sm text-muted-foreground">
          {t("bundles.noResults")}
        </p>
      ) : (
        <div className={CARD_GRID}>
          {filtered.map((bundle) => (
            <BundleCard
              key={bundle.id}
              bundle={bundle}
              catalog={byId}
              meta={bundle.version || ""}
              action={
                <Button variant="outline" size="sm" onClick={() => setSelected(bundle.id)}>
                  {t("common.info")}
                </Button>
              }
            />
          ))}
        </div>
      )}

      <Dialog
        open={selected !== null}
        onOpenChange={(next) => {
          if (!next) setSelected(null);
        }}
      >
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-3xl">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-3">
              <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-[10px] border border-border bg-muted">
                <Layers className="h-5 w-5" />
              </span>
              <span>
                {active?.name}
                <span className="block text-xs font-normal text-muted-foreground">
                  {[
                    active?.version,
                    active ? t("bundles.apps.count", { count: active.apps.length }) : "",
                  ]
                    .filter(Boolean)
                    .join(" • ")}
                </span>
              </span>
            </DialogTitle>
          </DialogHeader>
          {active ? (
            <div className="grid gap-4">
              <div>
                <h3 className="mb-1 text-sm font-semibold">{t("bundles.applications")}</h3>
                <div className="grid gap-2 sm:grid-cols-2">
                  {active.apps.map((app) => {
                    const resolved = alternativeFor(app.id);
                    const pkg = resolved ? byId.get(resolved) : undefined;
                    return (
                      <button
                        key={app.id}
                        type="button"
                        onClick={() => resolved && setDetailAppId(resolved)}
                        className="flex flex-col gap-1.5 rounded-lg border bg-card p-2 text-left transition-colors hover:bg-muted/40"
                      >
                        <span className="flex items-center gap-2">
                          {pkg?.iconDataURL ? (
                            <img
                              src={pkg.iconDataURL}
                              alt=""
                              className="h-8 w-8 shrink-0 rounded-lg border bg-muted object-cover"
                            />
                          ) : (
                            <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border bg-muted">
                              <Package className="h-4 w-4" />
                            </span>
                          )}
                          <span className="min-w-0">
                            <span className="block truncate text-sm font-bold">
                              {pkg?.name ?? app.id}
                            </span>
                            <span className="mt-0.5 flex flex-wrap gap-1">
                              {pkg?.category ? (
                                <span className="rounded-full bg-muted px-1.5 text-[10px] font-semibold uppercase">
                                  {pkg.category}
                                </span>
                              ) : null}
                              {pkg?.version ? (
                                <span className="rounded-full bg-muted px-1.5 text-[10px]">
                                  {pkg.version}
                                </span>
                              ) : null}
                            </span>
                          </span>
                        </span>
                        {pkg?.description ? (
                          <span className="line-clamp-2 text-[11px] text-muted-foreground">
                            {pkg.description}
                          </span>
                        ) : null}
                      </button>
                    );
                  })}
                </div>
              </div>
              {active.readme || active.description ? (
                <div className="markdown-body max-h-[50vh] overflow-auto break-words text-sm">
                  <ReactMarkdown
                    remarkPlugins={[remarkGfm]}
                    rehypePlugins={[rehypeRaw]}
                    disallowedElements={UNSAFE_MD_ELEMENTS}
                  >
                    {active.readme || active.description || ""}
                  </ReactMarkdown>
                </div>
              ) : null}
            </div>
          ) : null}
        </DialogContent>
      </Dialog>

      <AppDetailModal
        appId={detailAppId}
        byId={byId}
        onClose={() => setDetailAppId(null)}
        onOpenDetail={setDetailAppId}
      />
    </main>
  );
}
