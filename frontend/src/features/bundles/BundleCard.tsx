import { useState, type ReactNode } from "react";
import { Network } from "lucide-react";
import ReactMarkdown from "react-markdown";
import rehypeRaw from "rehype-raw";
import remarkGfm from "remark-gfm";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { StructureGraph } from "@/components/StructureGraph";
import { useT } from "@/i18n";
import type { CatalogApp } from "@/lib/apps";
import { bundleGraph, type AppBundle } from "@/lib/bundles";
import { UNSAFE_MD_ELEMENTS } from "@/lib/markdown";
import { bundleIcon } from "@/lib/bundleIcons";
import { ACCENT_BADGE, MUTED_BADGE } from "@/lib/styles";

/**
 * Bundle card shared by the Bundles view and the cluster Apps tab: icon
 * tile, name, builtin/app-count badges, description, a structure-preview
 * dialog (when the catalog is known) and a caller-provided action.
 */
export function BundleCard({
  bundle,
  catalog,
  meta,
  action,
}: {
  bundle: AppBundle;
  catalog?: Map<string, CatalogApp>;
  /** Left footer content (version, ...). */
  meta?: ReactNode;
  /** Right footer action, rendered after the structure-preview button. */
  action?: ReactNode;
}) {
  const { t } = useT();
  const [previewOpen, setPreviewOpen] = useState(false);
  const [readmeId, setReadmeId] = useState<string | null>(null);
  const graph = previewOpen && catalog ? bundleGraph(bundle, catalog) : null;
  const readmeApp = readmeId ? catalog?.get(readmeId) : undefined;
  const Icon = bundleIcon(bundle.icon);
  return (
    <div className="flex flex-col justify-between gap-3 rounded-lg border bg-card p-4">
      <div>
        <div className="mb-2.5 flex items-center gap-3">
          <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-xl border border-border bg-muted">
            <Icon className="h-6 w-6" />
          </span>
          <div className="min-w-0">
            <div className="truncate text-base font-bold">{bundle.name}</div>
            <div className="mt-1 flex flex-wrap gap-1.5">
              {bundle.source === "builtin" ? (
                <span className={ACCENT_BADGE}>{t("bundles.filter.builtin")}</span>
              ) : null}
              <span className={MUTED_BADGE}>
                {t("bundles.apps.count", { count: bundle.apps.length })}
              </span>
            </div>
          </div>
        </div>
        <p className="line-clamp-2 text-sm text-muted-foreground">{bundle.description || ""}</p>
      </div>
      {action || catalog || meta ? (
        <div className="flex flex-wrap items-center justify-between gap-2 border-t pt-2.5">
          <span className="text-xs text-muted-foreground">{meta}</span>
          <div className="flex flex-wrap items-center gap-2">
            {catalog ? (
              <Button
                variant="outline"
                size="sm"
                className="gap-1"
                onClick={() => setPreviewOpen(true)}
              >
                <Network className="h-3.5 w-3.5" />
                {t("bundles.preview")}
              </Button>
            ) : null}
            {action}
          </div>
        </div>
      ) : null}
      <Dialog open={previewOpen} onOpenChange={setPreviewOpen}>
        <DialogContent className="sm:max-w-5xl">
          <DialogHeader>
            <DialogTitle>
              {bundle.name} - {t("bundles.preview")}
            </DialogTitle>
          </DialogHeader>
          {graph ? (
            <StructureGraph
              frameless
              heightClass="h-[520px]"
              nodes={graph.nodes}
              edges={graph.edges}
              onSelect={(n) => setReadmeId(n.id)}
              selectable={(n) => catalog?.has(n.id) ?? false}
            />
          ) : null}
        </DialogContent>
      </Dialog>
      <Dialog open={!!readmeApp} onOpenChange={(open) => !open && setReadmeId(null)}>
        <DialogContent className="max-h-[90vh] max-w-3xl overflow-y-auto">
          <DialogHeader>
            <DialogTitle className="flex items-center gap-2">
              {readmeApp?.iconDataURL ? (
                <img
                  src={readmeApp.iconDataURL}
                  alt=""
                  className="h-8 w-8 rounded-md border border-border bg-muted object-cover"
                />
              ) : null}
              {readmeApp?.name ?? readmeId}
            </DialogTitle>
          </DialogHeader>
          <div className="markdown-body max-h-[60vh] overflow-auto break-words text-sm">
            {readmeApp?.readme ? (
              <ReactMarkdown
                remarkPlugins={[remarkGfm]}
                rehypePlugins={[rehypeRaw]}
                disallowedElements={UNSAFE_MD_ELEMENTS}
              >
                {readmeApp.readme}
              </ReactMarkdown>
            ) : (
              "No README.md provided."
            )}
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}
