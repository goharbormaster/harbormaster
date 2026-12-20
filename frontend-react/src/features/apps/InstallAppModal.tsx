import { useEffect, useState } from "react";
import ReactMarkdown from "react-markdown";
import rehypeRaw from "rehype-raw";
import remarkGfm from "remark-gfm";
import { Package, Rocket } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useT } from "@/i18n";
import { hasRequirements, requirementGroups, suggestedApps, type CatalogApp } from "@/lib/apps";
import { AppFieldsForm } from "@/features/clusters/AppFieldInputs";

function RequirementItem({
  id,
  byId,
  onOpenDetail,
}: {
  id: string;
  byId: Map<string, CatalogApp>;
  onOpenDetail: (id: string) => void;
}) {
  const dep = byId.get(id);
  const name = dep?.name || id;
  const icon = dep?.iconDataURL ? (
    <img src={dep.iconDataURL} alt="" className="mr-1.5 inline h-5 w-5 rounded object-cover" />
  ) : null;
  const label = <span>{name}</span>;
  if (!dep) {
    return (
      <span title="Not found in the app catalog" className="inline-flex items-center">
        {icon}
        {label}
      </span>
    );
  }
  return (
    <button
      type="button"
      className="inline-flex items-center text-primary hover:underline"
      title={`${name}${dep.version ? ` (${dep.version})` : ""} — view details`}
      onClick={() => onOpenDetail(id)}
    >
      {icon}
      {label}
    </button>
  );
}

/** Requirements/suggestions list (legacy renderRequirementsHTML parity). */
export function RequirementsList({
  app,
  byId,
  onOpenDetail,
}: {
  app: CatalogApp;
  byId: Map<string, CatalogApp>;
  onOpenDetail: (id: string) => void;
}) {
  const groups = requirementGroups(app);
  const suggested = suggestedApps(app);
  if (!groups.length && !suggested.length) return null;
  return (
    <div className="app-requirements">
      {groups.length > 0 ? (
        <div className="mb-1">
          <div className="text-xs font-semibold">Requires</div>
          <ul className="mt-2 list-disc pl-5">
            {groups.map((group, gi) => (
              <li key={gi} className="text-sm">
                {group.map((id, ii) => (
                  <span key={id}>
                    {ii > 0 ? <span className="mx-1 text-muted-foreground">or</span> : null}
                    <RequirementItem id={id} byId={byId} onOpenDetail={onOpenDetail} />
                  </span>
                ))}
                {group.length > 1 ? (
                  <span className="ml-1 text-xs text-muted-foreground">— any one of these</span>
                ) : null}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
      {suggested.length > 0 ? (
        <div>
          <div className="text-xs font-semibold">Suggested</div>
          <ul className="mt-2 list-disc pl-5">
            {suggested.map((id) => (
              <li key={id} className="text-sm">
                <RequirementItem id={id} byId={byId} onOpenDetail={onOpenDetail} />
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </div>
  );
}

export interface InstallForm {
  namespace: string;
  release: string;
  valuesYaml: string;
  force: boolean;
  /** Values for the app's declared schema fields (.Fields.*). */
  fields: Record<string, string>;
}

export function InstallAppModal({
  app,
  byId,
  onClose,
  onSubmit,
  submitting,
  onOpenDetail,
}: {
  app: CatalogApp | null;
  byId: Map<string, CatalogApp>;
  onClose: () => void;
  onSubmit: (form: InstallForm) => void;
  submitting: boolean;
  onOpenDetail: (id: string) => void;
}) {
  const { t } = useT();
  const [form, setForm] = useState<InstallForm>({
    namespace: "default",
    release: "",
    valuesYaml: "",
    force: false,
    fields: {},
  });

  useEffect(() => {
    if (app) {
      setForm({
        namespace: app.defaultNamespace || "default",
        release: app.id,
        valuesYaml: app.defaultValues || "",
        force: false,
        fields: Object.fromEntries(
          (app.fields ?? []).map((f) => [f.key, f.default ?? ""]),
        ),
      });
    }
  }, [app]);

  if (!app) return null;
  const requires = requirementGroups(app);
  const showRequirements = hasRequirements(app);
  const missingRequired = (app.fields ?? []).some(
    (f) => f.required && !(form.fields[f.key] ?? f.default ?? "").trim(),
  );

  return (
    <Dialog
      open={app !== null}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-h-[92vh] w-[min(94vw,72rem)] overflow-y-auto sm:max-w-none">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-3">
            {app.iconDataURL ? (
              <img
                src={app.iconDataURL}
                alt=""
                className="h-10 w-10 rounded-[10px] border border-border bg-muted object-cover"
              />
            ) : (
              <span className="flex h-10 w-10 items-center justify-center rounded-[10px] border border-border bg-muted">
                <Package className="h-5 w-5" />
              </span>
            )}
            <span>
              {`Install ${app.name}`}
              <span className="block text-xs font-normal text-muted-foreground">
                {app.category} • {app.version}
              </span>
            </span>
          </DialogTitle>
        </DialogHeader>

        <div className="grid gap-4">
          <div>
            <Label>{t("apps.readme.md")}</Label>
            <div className="markdown-body mt-1 max-h-[300px] overflow-auto break-words rounded-md border p-3 text-sm">
              {app.readme ? (
                <ReactMarkdown remarkPlugins={[remarkGfm]} rehypePlugins={[rehypeRaw]}>{app.readme}</ReactMarkdown>
              ) : (
                "No README.md provided."
              )}
            </div>
          </div>

          {showRequirements ? (
            <div className="rounded-md border p-3">
              <RequirementsList app={app} byId={byId} onOpenDetail={onOpenDetail} />
              <p className="mt-2 text-xs text-muted-foreground">
                {requires.length > 0
                  ? "Missing required dependencies are installed automatically before this app — or tick “Install anyway” below to skip them. Click a name to view its details."
                  : "Suggested apps are optional companions — they are not installed automatically. Click a name to view its details."}
              </p>
            </div>
          ) : null}

          <div className="grid gap-3 sm:grid-cols-2">
            <div className="grid gap-1.5">
              <Label>{t("apps.target.namespace")}</Label>
              <Input
                value={form.namespace}
                placeholder="argocd"
                aria-label={t("apps.target.namespace")}
                onChange={(e) => setForm((f) => ({ ...f, namespace: e.target.value }))}
              />
            </div>
            <div className="grid gap-1.5">
              <Label>{t("apps.release.name")}</Label>
              <Input
                value={form.release}
                placeholder="argocd"
                aria-label={t("apps.release.name")}
                onChange={(e) => setForm((f) => ({ ...f, release: e.target.value }))}
              />
            </div>
          </div>

          {(app.fields?.length ?? 0) > 0 ? (
            <div className="grid gap-2">
              <Label>{t("apps.install.fields")}</Label>
              <AppFieldsForm
                fields={app.fields ?? []}
                values={form.fields}
                disabled={submitting}
                onChange={(key, v) =>
                  setForm((f) => ({ ...f, fields: { ...f.fields, [key]: v } }))
                }
              />
            </div>
          ) : null}

          {requires.length > 0 ? (
            <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
              <Checkbox
                checked={form.force}
                aria-label="Install anyway — skip required dependencies"
                onCheckedChange={(v) => setForm((f) => ({ ...f, force: v === true }))}
              />
              Install anyway — skip required dependencies
            </label>
          ) : null}

          {app.type === "helm" ? (
            <div className="grid gap-1.5">
              <Label>{t("apps.helm.values.override.values.yaml")}</Label>
              <Textarea
                rows={7}
                spellCheck={false}
                className="font-mono text-xs"
                value={form.valuesYaml}
                aria-label={t("apps.helm.values.override.values.yaml")}
                onChange={(e) => setForm((f) => ({ ...f, valuesYaml: e.target.value }))}
              />
            </div>
          ) : null}
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t("settings.cancel")}
          </Button>
          <Button disabled={submitting || missingRequired} onClick={() => onSubmit(form)}>
            <Rocket className="mr-1 h-4 w-4" />
            {submitting ? "Installing..." : "Install"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
