import type { CatalogApp } from "@/lib/apps";
import { AppsPanel, type AppRepoRow } from "./AppsPanel";

/** Settings → Apps: the catalog overview and the app-repository editor. */
export function AppsTab({
  apps,
  loading,
  onOpenApps,
  repositories,
  onRepositoriesChange,
  canSync,
}: {
  apps: CatalogApp[];
  loading: boolean;
  onOpenApps: () => void;
  repositories: AppRepoRow[];
  onRepositoriesChange: (repos: AppRepoRow[]) => void;
  canSync: boolean;
}) {
  return (
    <AppsPanel
      apps={apps}
      loading={loading}
      onOpenApps={onOpenApps}
      repositories={repositories}
      onRepositoriesChange={onRepositoriesChange}
      canSync={canSync}
    />
  );
}
