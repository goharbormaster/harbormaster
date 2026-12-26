import { useMemo } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import type { AppBundle } from "@/lib/bundles";

/** Active bundle filters: free-text search + source (builtin/uploaded/repository). */
export interface BundleFilters {
  search: string;
  source: string | null;
}

export const EMPTY_BUNDLE_FILTERS: BundleFilters = { search: "", source: null };

export function filterBundles(bundles: AppBundle[], filters: BundleFilters): AppBundle[] {
  const q = filters.search.trim().toLowerCase();
  return bundles
    .filter((b) => !filters.source || b.source === filters.source)
    .filter((b) => !q || `${b.id} ${b.name} ${b.description ?? ""}`.toLowerCase().includes(q));
}

const SOURCE_ORDER = ["builtin", "uploaded", "repository"];

/** Search box + source chips, shared by the Bundles view and the cluster Apps tab. */
export function BundleFilterBar({
  bundles,
  filters,
  onChange,
}: {
  bundles: AppBundle[];
  filters: BundleFilters;
  onChange: (next: BundleFilters) => void;
}) {
  const { t } = useT();
  const sourceCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const b of bundles) {
      const source = b.source || "builtin";
      counts.set(source, (counts.get(source) || 0) + 1);
    }
    return counts;
  }, [bundles]);

  return (
    <div className="mb-3 grid gap-2">
      <Input
        type="search"
        value={filters.search}
        placeholder={t("bundles.search")}
        aria-label={t("bundles.search")}
        className="max-w-md"
        onChange={(e) => onChange({ ...filters, search: e.target.value })}
      />
      <div className="flex items-start gap-1.5" role="group" aria-label={t("bundles.filter.source")}>
        <span className="w-24 shrink-0 py-1.5 text-xs font-medium text-muted-foreground">
          {t("bundles.filter.source")}
        </span>
        <div className="flex flex-1 flex-wrap gap-1.5">
          <Button
            size="sm"
            variant={filters.source === null ? "default" : "outline"}
            onClick={() => onChange({ ...filters, source: null })}
          >
            {t("common.all")} ({bundles.length})
          </Button>
          {SOURCE_ORDER.filter((s) => sourceCounts.has(s)).map((s) => (
            <Button
              key={s}
              size="sm"
              variant={filters.source === s ? "default" : "outline"}
              onClick={() => onChange({ ...filters, source: filters.source === s ? null : s })}
            >
              {t(`bundles.filter.${s}`)} ({sourceCounts.get(s)})
            </Button>
          ))}
        </div>
      </div>
    </div>
  );
}
