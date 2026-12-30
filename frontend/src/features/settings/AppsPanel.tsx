import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Trash2, RefreshCw, Plus } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";

interface AppRepoStatus {
  name: string;
  source: string;
  path: string;
  branch?: string;
  state: string;
  apps: number;
  bundles?: number;
  lastSyncedAt?: string;
  lastError?: string;
}

export type AppRepoRow = { name?: string; source?: string; path?: string; branch?: string };

export function AppsPanel({
  repositories,
  onRepositoriesChange,
  canSync,
}: {
  repositories: AppRepoRow[];
  onRepositoriesChange: (repos: AppRepoRow[]) => void;
  canSync: boolean;
}) {
  const { t } = useT();
  const queryClient = useQueryClient();

  const statusQuery = useQuery<AppRepoStatus[]>({
    queryKey: ["app-repo-status"],
    queryFn: () => api.get<AppRepoStatus[]>("/api/apps/repositories/status"),
  });
  const statuses = statusQuery.data ?? [];

  const syncMutation = useMutation({
    mutationFn: async () =>
      api.post<AppRepoStatus[]>("/api/apps/repositories/sync", {}),
    onSuccess: () => {
      toast.success(t("settings.app.repo.synced"));
      void queryClient.invalidateQueries({ queryKey: ["app-repo-status"] });
      void queryClient.invalidateQueries({ queryKey: ["apps"] });
      void queryClient.invalidateQueries({ queryKey: ["bundles"] });
    },
    onError: (err) =>
      toast.error(
        err instanceof ApiError ? err.body : t("settings.app.repo.state.error"),
      ),
  });

  const setRepo = (i: number, patch: Partial<AppRepoRow>) =>
    onRepositoriesChange(
      repositories.map((r, idx) => (idx === i ? { ...r, ...patch } : r)),
    );
  // Unsaved rows would be ignored by the sync (it reads the persisted
  // list), so block it until the form is saved.
  const dirty =
    statusQuery.isSuccess &&
    JSON.stringify(statuses.map((s) => s.name).sort()) !==
      JSON.stringify(repositories.map((r) => r.name ?? "").sort());

  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h3 className="text-sm font-semibold">{t("settings.app.repositories")}</h3>
          <p className="text-xs text-muted-foreground">
            {t("settings.app.repositories.hint")}
          </p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={!canSync || syncMutation.isPending || dirty}
          onClick={() => syncMutation.mutate()}
        ><RefreshCw />
          {t("settings.app.repo.sync")}
        </Button>
      </div>

      <div className="grid gap-2">
        {repositories.map((repo, i) => {
          // Status comes from the persisted list: match by name, not index.
          const st = repo.name ? statuses.find((s) => s.name === repo.name) : undefined;
          return (
            <div key={i} className="grid gap-2 rounded-md border p-2">
              <div className="grid gap-2 sm:grid-cols-2">
                <div className="grid content-start gap-1.5">
                  <Label>{t("settings.app.repo.name")}</Label>
                  <Input
                    value={repo.name || ""}
                    placeholder="my-apps"
                    aria-label={t("settings.app.repo.name")}
                    onChange={(e) => setRepo(i, { name: e.target.value })}
                  />
                </div>
                <div className="grid content-start gap-1.5">
                  <Label>{t("settings.app.repo.source")}</Label>
                  <Input
                    value={repo.source || ""}
                    placeholder="https://github.com/org/apps.git or C:\\apps"
                    aria-label={t("settings.app.repo.source")}
                    onChange={(e) => setRepo(i, { source: e.target.value })}
                  />
                </div>
                <div className="grid content-start gap-1.5">
                  <Label>{t("settings.app.repo.path")}</Label>
                  <Input
                    value={repo.path || ""}
                    placeholder="apps"
                    aria-label={t("settings.app.repo.path")}
                    onChange={(e) => setRepo(i, { path: e.target.value })}
                  />
                </div>
                <div className="grid content-start gap-1.5">
                  <Label>{t("settings.app.repo.branch")}</Label>
                  <Input
                    value={repo.branch || ""}
                    placeholder="main"
                    aria-label={t("settings.app.repo.branch")}
                    onChange={(e) => setRepo(i, { branch: e.target.value })}
                  />
                </div>
              </div>
              <div className="flex flex-wrap items-center gap-2">
                {st ? (
                  <span className="text-xs text-muted-foreground">
                    {t(`settings.app.repo.state.${st.state}`)} ·{" "}
                    {t("settings.app.repo.apps", { count: st.apps })} ·{" "}
                    {t("settings.app.repo.bundles", { count: st.bundles ?? 0 })}
                    {st.lastSyncedAt
                      ? ` · ${t("settings.app.repo.last.synced")}: ${new Date(st.lastSyncedAt).toLocaleString()}`
                      : ""}
                  </span>
                ) : null}
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="ml-auto text-destructive hover:text-destructive"
                  aria-label={t("settings.app.repo.remove")}
                  onClick={() =>
                    onRepositoriesChange(
                      repositories.filter((_, idx) => idx !== i),
                    )
                  }
                >
                  <Trash2 className="h-4 w-4" />
                </Button>
              </div>
              {st?.state === "error" && st.lastError ? (
                <p className="break-words text-xs text-destructive">{st.lastError}</p>
              ) : null}
            </div>
          );
        })}
      </div>

      <div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={() =>
            onRepositoriesChange([
              ...repositories,
              { name: "", source: "", path: "", branch: "" },
            ])
          }
        ><Plus />
          {t("settings.app.repo.add")}
        </Button>
      </div>
    </div>
  );
}
