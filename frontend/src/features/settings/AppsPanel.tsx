import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import type { CatalogApp } from "@/lib/apps";

interface AppRepoStatus {
  name: string;
  source: string;
  path: string;
  branch?: string;
  state: string;
  apps: number;
  lastSyncedAt?: string;
  lastError?: string;
}

export type AppRepoRow = { name?: string; source?: string; path?: string; branch?: string };

export function AppsPanel({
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
    onSuccess: (list) => {
      toast.success(t("settings.app.repo.synced"));
      void queryClient.invalidateQueries({ queryKey: ["app-repo-status"] });
      void queryClient.invalidateQueries({ queryKey: ["apps"] });
      void list;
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

  return (
    <div>
      <div className="mb-3 flex flex-wrap items-start justify-between gap-2">
        <div>
          <h2 className="text-base font-semibold">{t("settings.app.catalog")}</h2>
          <p className="text-sm text-muted-foreground">
            {t("settings.built.in.and.custom.apps.with")}
          </p>
        </div>
        <Button variant="outline" size="sm" onClick={onOpenApps}>
          {t("settings.open.apps")}
        </Button>
      </div>

      <div className="mb-4 grid gap-3 rounded-lg border p-3">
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
            disabled={!canSync || syncMutation.isPending}
            onClick={() => syncMutation.mutate()}
          >
            {t("settings.app.repo.sync")}
          </Button>
        </div>

        <div className="grid gap-2">
          {repositories.map((repo, i) => {
            const st = statuses[i];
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
                      placeholder="https://github.com/org/apps.git or C:\apps"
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
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() =>
                      onRepositoriesChange(
                        repositories.filter((_, idx) => idx !== i),
                      )
                    }
                  >
                    {t("settings.app.repo.remove")}
                  </Button>
                  {st ? (
                    <span className="text-xs text-muted-foreground">
                      {t(`settings.app.repo.state.${st.state}`)} ·{" "}
                      {t("settings.app.repo.apps", { count: st.apps })}
                      {st.lastSyncedAt
                        ? ` · ${t("settings.app.repo.last.synced")}: ${new Date(st.lastSyncedAt).toLocaleString()}`
                        : ""}
                    </span>
                  ) : null}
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
          >
            {t("settings.app.repo.add")}
          </Button>
        </div>
      </div>
      {loading ? (
        <p className="text-sm text-muted-foreground">{t("settings.loading.apps")}</p>
      ) : apps.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("settings.no.apps.in.the.catalog")}</p>
      ) : (
        <div>
          {apps.map((app) => (
            <div key={app.id} className="flex flex-wrap items-baseline gap-2 border-b py-2">
              <strong>{app.name || app.id}</strong>
              <span className="text-xs text-muted-foreground">
                (
                {app.builtIn
                  ? "built-in"
                  : app.source
                    ? `remote ${app.source.replace(/^repo:/, "")}`
                    : "custom"}
                , {app.type || "app"}
                {app.category ? `, ${app.category}` : ""})
              </span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
