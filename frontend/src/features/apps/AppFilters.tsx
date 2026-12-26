import { useMemo, useState } from "react";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { appSourceKind, type AppSourceKind, type CatalogApp } from "@/lib/apps";

/** Active catalog filters shared by the Apps view and the cluster Apps tab. */
export interface AppFilters {
  category: string | null;
  type: string | null;
  source: AppSourceKind | null;
}

export interface AppFilterCounts {
  category: Map<string, number>;
  type: Map<string, number>;
  source: Map<AppSourceKind, number>;
}

const EMPTY_FILTERS: AppFilters = { category: null, type: null, source: null };

function countBy<T>(apps: CatalogApp[], valueOf: (app: CatalogApp) => T | null): Map<T, number> {
  const counts = new Map<T, number>();
  for (const app of apps) {
    const value = valueOf(app);
    if (value !== null) counts.set(value, (counts.get(value) || 0) + 1);
  }
  return counts;
}

/**
 * Filter state with the counts every selector shows. Selections reset
 * when their value disappears (e.g. after deleting its last app), using
 * the render-phase update pattern instead of an effect.
 */
export function useAppFilters(apps: CatalogApp[]): {
  filters: AppFilters;
  setFilters: (next: AppFilters) => void;
  counts: AppFilterCounts;
} {
  const [filters, setFilters] = useState<AppFilters>(EMPTY_FILTERS);
  const counts = useMemo<AppFilterCounts>(
    () => ({
      category: countBy(apps, (a) => String(a.category || "").trim() || null),
      type: countBy(apps, (a) => String(a.type || "").trim() || null),
      source: countBy(apps, (a) => appSourceKind(a)),
    }),
    [apps],
  );

  const [prevCounts, setPrevCounts] = useState(counts);
  if (counts !== prevCounts) {
    setPrevCounts(counts);
    setFilters((f) => {
      const next: AppFilters = {
        category: f.category && counts.category.has(f.category) ? f.category : null,
        type: f.type && counts.type.has(f.type) ? f.type : null,
        source: f.source && counts.source.has(f.source) ? f.source : null,
      };
      return next.category === f.category && next.type === f.type && next.source === f.source
        ? f
        : next;
    });
  }

  return { filters, setFilters, counts };
}

export function appMatchesFilters(app: CatalogApp, filters: AppFilters): boolean {
  return (
    (!filters.category || String(app.category || "").trim() === filters.category) &&
    (!filters.type || String(app.type || "").trim() === filters.type) &&
    (!filters.source || appSourceKind(app) === filters.source)
  );
}

const SOURCE_ORDER: AppSourceKind[] = ["builtin", "repository", "uploaded"];

function FilterRow({
  label,
  allLabel,
  total,
  values,
  selected,
  onSelect,
}: {
  label: string;
  allLabel: string;
  total: number;
  values: { value: string; label: string; count: number }[];
  selected: string | null;
  onSelect: (value: string | null) => void;
}) {
  return (
    <div className="flex items-start gap-1.5">
      <span className="w-24 shrink-0 py-1.5 text-xs font-medium text-muted-foreground">{label}</span>
      <div className="flex flex-1 flex-wrap gap-1.5">
        <Button size="sm" variant={selected === null ? "default" : "outline"} onClick={() => onSelect(null)}>
          {allLabel} ({total})
        </Button>
        {values.map((v) => (
          <Button
            key={v.value}
            size="sm"
            variant={selected === v.value ? "default" : "outline"}
            onClick={() => onSelect(selected === v.value ? null : v.value)}
          >
            {v.label} ({v.count})
          </Button>
        ))}
      </div>
    </div>
  );
}

/** Category / type / upload-type filter chips for a catalog list. */
export function AppFilterBar({
  total,
  counts,
  filters,
  onChange,
}: {
  total: number;
  counts: AppFilterCounts;
  filters: AppFilters;
  onChange: (next: AppFilters) => void;
}) {
  const { t } = useT();
  const all = t("common.all");
  const sorted = (m: Map<string, number>) =>
    [...m.entries()].sort(([a], [b]) => a.localeCompare(b)).map(([value, count]) => ({ value, label: value, count }));

  return (
    <div className="mb-4 grid gap-2" role="group" aria-label={t("apps.filters")}>
      <FilterRow
        label={t("apps.filter.categories")}
        allLabel={all}
        total={total}
        values={sorted(counts.category)}
        selected={filters.category}
        onSelect={(category) => onChange({ ...filters, category })}
      />
      <FilterRow
        label={t("apps.filter.type")}
        allLabel={all}
        total={total}
        values={sorted(counts.type)}
        selected={filters.type}
        onSelect={(type) => onChange({ ...filters, type })}
      />
      <FilterRow
        label={t("apps.filter.upload.type")}
        allLabel={all}
        total={total}
        values={SOURCE_ORDER.filter((s) => counts.source.has(s)).map((s) => ({
          value: s,
          label: t(`bundles.filter.${s}`),
          count: counts.source.get(s) || 0,
        }))}
        selected={filters.source}
        onSelect={(source) => onChange({ ...filters, source: source as AppSourceKind | null })}
      />
    </div>
  );
}
