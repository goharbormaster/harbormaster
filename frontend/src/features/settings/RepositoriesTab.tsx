import { Plus, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";
import { useT } from "@/i18n";
import type { SettingsShape } from "./types";

type RepositoriesValue = NonNullable<SettingsShape["repositories"]>;
export type HelmRepoRow = { name: string; url: string };

/**
 * Settings → Repositories: Helm repository URL overrides (by repo name),
 * the container image registry mirror and the default kube-vip image.
 */
export function RepositoriesTab({
  value,
  onChange,
  helmRepos,
  onHelmReposChange,
}: {
  value: RepositoriesValue | undefined;
  onChange: (next: RepositoriesValue) => void;
  helmRepos: HelmRepoRow[];
  onHelmReposChange: (next: HelmRepoRow[]) => void;
}) {
  const { t } = useT();
  const v = value ?? {};
  const setRepo = (i: number, patch: Partial<HelmRepoRow>) =>
    onHelmReposChange(helmRepos.map((r, idx) => (idx === i ? { ...r, ...patch } : r)));
  return (
    <div>
      <Field
        label={t("settings.helm.repository.overrides")}
        hint={t("settings.by.repo.name.wins.over.the")}
      >
        <div className="grid gap-2">
          {helmRepos.map((repo, i) => (
            <div key={i} className="flex items-center gap-2">
              <Input
                value={repo.name}
                placeholder="argo"
                aria-label={t("settings.helm.repo.name")}
                className="max-w-44"
                onChange={(e) => setRepo(i, { name: e.target.value })}
              />
              <Input
                value={repo.url}
                placeholder="https://example.com/charts"
                aria-label={t("settings.helm.repo.url")}
                className="flex-1"
                onChange={(e) => setRepo(i, { url: e.target.value })}
              />
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="h-8 w-8 shrink-0"
                title={t("settings.helm.repo.remove")}
                aria-label={t("settings.helm.repo.remove")}
                onClick={() => onHelmReposChange(helmRepos.filter((_, idx) => idx !== i))}
              >
                <X className="h-4 w-4" />
              </Button>
            </div>
          ))}
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="mt-2 w-fit"
          onClick={() => onHelmReposChange([...helmRepos, { name: "", url: "" }])}
        >
          <Plus className="mr-1 h-3.5 w-3.5" />
          {t("settings.add.repository")}
        </Button>
      </Field>
      <div className="mt-3 grid gap-3 sm:grid-cols-2">
        <Field
          label={t("settings.container.image.registry.mirror")}
          hint={t("settings.helm.repo.mirror.hint")}
        >
          <Input
            value={v.imageRegistryMirror || ""}
            placeholder="harbor.local/proxy (empty = off)"
            aria-label={t("settings.container.image.registry.mirror")}
            onChange={(e) => onChange({ ...v, imageRegistryMirror: e.target.value })}
          />
        </Field>
        <Field
          label={t("settings.default.kube.vip.image")}
          hint={t("settings.applied.to.new.deploys.when.the")}
        >
          <Input
            value={v.defaultKubeVIPImage || ""}
            placeholder="ghcr.io/kube-vip/kube-vip:v0.8.7"
            aria-label={t("settings.default.kube.vip.image")}
            onChange={(e) => onChange({ ...v, defaultKubeVIPImage: e.target.value })}
          />
        </Field>
      </div>
    </div>
  );
}
