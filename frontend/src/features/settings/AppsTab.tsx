import { AppsPanel, type AppRepoRow } from "./AppsPanel";

/** Settings → Apps: the app-repository editor. */
export function AppsTab({
  repositories,
  onRepositoriesChange,
  canSync,
}: {
  repositories: AppRepoRow[];
  onRepositoriesChange: (repos: AppRepoRow[]) => void;
  canSync: boolean;
}) {
  return (
    <AppsPanel
      repositories={repositories}
      onRepositoriesChange={onRepositoriesChange}
      canSync={canSync}
    />
  );
}
