import { useState, type ReactNode } from "react";
import { Layers, Network } from "lucide-react";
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
  const graph = previewOpen && catalog ? bundleGraph(bundle, catalog) : null;
  return (
    <div className="flex flex-col justify-between gap-3 rounded-lg border bg-card p-4">
      <div>
        <div className="mb-2.5 flex items-center gap-3">
          <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-xl border border-border bg-muted">
            <Layers className="h-6 w-6" />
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
            <StructureGraph frameless heightClass="h-[520px]" nodes={graph.nodes} edges={graph.edges} />
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  );
}
