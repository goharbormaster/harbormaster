import { useEffect, useMemo, useRef, useState } from "react";
import ReactMarkdown from "react-markdown";
import rehypeRaw from "rehype-raw";
import remarkGfm from "remark-gfm";
import { UNSAFE_MD_ELEMENTS } from "@/lib/markdown";
import { useQuery } from "@tanstack/react-query";
import { ChevronDown, Layers, ListTree, Network, Package, Rocket, X, ChevronLeft } from "lucide-react";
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
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { errText } from "@/lib/errors";
import { hasRequirements, requirementGroups, suggestedApps, type CatalogApp, type InstallForm } from "@/lib/apps";
export type { InstallForm };
import { AppFieldsForm } from "@/features/clusters/AppFieldInputs";
import { ChartVersionSelect } from "@/features/apps/ChartVersionSelect";
import { YamlEditor } from "@/components/YamlEditor";
import { StructureGraph } from "@/components/StructureGraph";
import { objectsToGraph } from "@/lib/structure";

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


export function InstallAppModal({
  app,
  byId,
  onClose,
  onSubmit,
  submitting,
  onOpenDetail,
  clusterRef,
  initial,
  step,
  submitLabel,
}: {
  app: CatalogApp | null;
  byId: Map<string, CatalogApp>;
  onClose: () => void;
  onSubmit: (form: InstallForm) => void;
  submitting: boolean;
  onOpenDetail: (id: string) => void;
  /** Target cluster: enables the structure preview (helm template). */
  clusterRef?: string;
  /** Pre-filled form (reopening a wizard step keeps its edits). */
  initial?: Partial<InstallForm>;
  /** Bundle wizard navigation (Previous button + progress). */
  step?: { index: number; count: number; onPrevious: (form: InstallForm) => void };
  /** Primary button text (Next/Finish in the bundle wizard). */
  submitLabel?: string;
}) {
  const { t } = useT();
  const [previewOpen, setPreviewOpen] = useState(false);
  const [previewMode, setPreviewMode] = useState<"graph" | "list">("graph");
  const [previewFilter, setPreviewFilter] = useState("");
  const [form, setForm] = useState<InstallForm>({
    namespace: "default",
    release: "",
    version: "",
    valuesYaml: "",
    force: false,
    fields: {},
    requiresChoice: {},
  });

  // Applied once per app/step change (the initial object is not
  // memoized by callers, so it must not be a dependency). The step
  // index matters when consecutive wizard steps install the same app.
  const initialRef = useRef(initial);
  useEffect(() => {
    initialRef.current = initial;
  });
  useEffect(() => {
    if (app) {
      const seed = initialRef.current;
      setForm({
        namespace: seed?.namespace ?? app.defaultNamespace ?? "default",
        release: seed?.release ?? app.id,
        version: seed?.version ?? "",
        valuesYaml: seed?.valuesYaml ?? app.defaultValues ?? "",
        force: seed?.force ?? false,
        fields:
          seed?.fields ??
          Object.fromEntries((app.fields ?? []).map((f) => [f.key, f.default ?? ""])),
        // Default each alternative group to its first (preferred) app;
        // the operator can pick another below.
        requiresChoice:
          seed?.requiresChoice ??
          Object.fromEntries(
            requirementGroups(app)
              .filter((group) => group.length > 1)
              .map((group) => [group.join("|"), group[0]]),
          ),
      });
    }
  }, [app, step?.index]);

  // Preview runs helm template server-side; debounce the keystroke-driven
  // form so typing YAML does not fire one request per character.
  const [previewInput, setPreviewInput] = useState(form);
  useEffect(() => {
    const timer = setTimeout(() => setPreviewInput(form), 400);
    return () => clearTimeout(timer);
  }, [form]);

  const previewQuery = useQuery<{
    objects?: { kind: string; name: string; namespace?: string; ownerKind?: string; ownerName?: string }[];
  }>({
    queryKey: [
      "app-preview",
      app?.id,
      clusterRef,
      previewInput.namespace,
      previewInput.release,
      previewInput.version,
      previewInput.valuesYaml,
      previewInput.fields,
    ],
    queryFn: () =>
      api.post("/api/apps/preview", {
        appId: app?.id,
        cluster: clusterRef,
        namespace: previewInput.namespace,
        release: previewInput.release,
        version: previewInput.version,
        valuesYaml: previewInput.valuesYaml,
        fields: previewInput.fields,
      }),
    enabled: previewOpen && !!app && !!clusterRef && ["helm", "manifest", "kustomize"].includes(String(app.type)),
    retry: false,
  });
  const previewObjects = useMemo(() => {
    const q = previewFilter.trim().toLowerCase();
    const objects = previewQuery.data?.objects ?? [];
    return q
      ? objects.filter((o) => `${o.kind} ${o.name} ${o.namespace ?? ""}`.toLowerCase().includes(q))
      : objects;
  }, [previewQuery.data, previewFilter]);
  const previewGroups = useMemo(() => {
    const byKind = new Map<string, string[]>();
    for (const obj of previewObjects) {
      byKind.set(obj.kind, [...(byKind.get(obj.kind) ?? []), obj.name]);
    }
    return [...byKind.entries()].sort(([a], [b]) => a.localeCompare(b));
  }, [previewObjects]);
  const previewGraph = useMemo(() => objectsToGraph(previewObjects), [previewObjects]);

  if (!app) return null;
  const requires = requirementGroups(app);
  const showRequirements = hasRequirements(app);
  const missingRequiredKeys = new Set(
    (app.fields ?? [])
      .filter((f) => f.required && !(form.fields[f.key] ?? f.default ?? "").trim())
      .map((f) => f.key),
  );
  const missingRequired = missingRequiredKeys.size > 0;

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
                <ReactMarkdown
                  remarkPlugins={[remarkGfm]}
                  rehypePlugins={[rehypeRaw]}
                  disallowedElements={UNSAFE_MD_ELEMENTS}
                >
                  {app.readme}
                </ReactMarkdown>
              ) : (
                "No README.md provided."
              )}
            </div>
          </div>

          {showRequirements ? (
            <div className="rounded-md border p-3">
              <RequirementsList app={app} byId={byId} onOpenDetail={onOpenDetail} />
              {requires
                .filter((group) => group.length > 1)
                .map((group) => {
                  const key = group.join("|");
                  const chosen = form.requiresChoice[key] ?? group[0];
                  return (
                    <div key={key} className="mt-3 grid gap-1.5">
                      <span className="text-xs font-semibold">Install one of</span>
                      <div className="flex flex-wrap gap-2">
                        {group.map((id) => {
                          const dep = byId.get(id);
                          return (
                            <Button
                              key={id}
                              type="button"
                              size="sm"
                              variant={chosen === id ? "default" : "outline"}
                              disabled={submitting}
                              onClick={() =>
                                setForm((f) => ({
                                  ...f,
                                  requiresChoice: { ...f.requiresChoice, [key]: id },
                                }))
                              }
                            >
                              {dep?.iconDataURL ? (
                                <img src={dep.iconDataURL} alt="" className="h-4 w-4 rounded object-cover" />
                              ) : null}
                              {dep?.name ?? id}
                            </Button>
                          );
                        })}
                      </div>
                    </div>
                  );
                })}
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
            <ChartVersionSelect
              app={app}
              value={form.version}
              onChange={(v) => setForm((f) => ({ ...f, version: v }))}
              disabled={submitting}
            />
          </div>

          {(app.fields?.length ?? 0) > 0 ? (
            <div className="grid gap-2">
              <Label>{t("apps.install.fields")}</Label>
              <AppFieldsForm
                fields={app.fields ?? []}
                values={form.fields}
                disabled={submitting}
                invalidKeys={missingRequiredKeys}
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
              <YamlEditor
                className="h-56"
                value={form.valuesYaml}
                ariaLabel={t("apps.helm.values.override.values.yaml")}
                onChange={(v) => setForm((f) => ({ ...f, valuesYaml: v }))}
              />
            </div>
          ) : null}
        </div>

        {app.type === "helm" ? (
          <div className="rounded-lg border">
            <button
              type="button"
              aria-expanded={previewOpen}
              className="flex w-full items-center justify-between px-3 py-2 text-sm font-semibold"
              onClick={() => setPreviewOpen((v) => !v)}
            >
              <span className="flex items-center gap-2">
                <Layers className="h-4 w-4 text-muted-foreground" />
                {t("apps.preview.title")}
              </span>
              <ChevronDown
                className={`h-4 w-4 transition-transform ${previewOpen ? "" : "-rotate-90"}`}
              />
            </button>
            {previewOpen ? (
              <div className="grid gap-2 border-t px-3 py-2 text-sm">
                <div className="flex flex-wrap items-center gap-2">
                  <Input
                    type="search"
                    value={previewFilter}
                    placeholder={t("structure.search")}
                    aria-label={t("structure.search")}
                    className="h-8 max-w-64"
                    onChange={(e) => setPreviewFilter(e.target.value)}
                  />
                  <div className="ml-auto flex rounded-md border p-0.5" role="group" aria-label="View mode">
                    <Button
                      size="sm"
                      variant={previewMode === "graph" ? "default" : "ghost"}
                      className="h-7 gap-1 px-2"
                      onClick={() => setPreviewMode("graph")}
                    >
                      <Network className="h-3.5 w-3.5" />
                      {t("structure.view.graph")}
                    </Button>
                    <Button
                      size="sm"
                      variant={previewMode === "list" ? "default" : "ghost"}
                      className="h-7 gap-1 px-2"
                      onClick={() => setPreviewMode("list")}
                    >
                      <ListTree className="h-3.5 w-3.5" />
                      {t("structure.view.list")}
                    </Button>
                  </div>
                </div>
                {!clusterRef ? (
                  <p className="text-muted-foreground">{t("apps.preview.need.cluster")}</p>
                ) : previewQuery.isPending ? (
                  <p className="text-muted-foreground">{t("common.loading")}</p>
                ) : previewQuery.isError ? (
                  <p className="text-destructive">{errText(previewQuery.error)}</p>
                ) : previewObjects.length === 0 ? (
                  <p className="text-muted-foreground">{t("apps.preview.empty")}</p>
                ) : previewMode === "graph" ? (
                  <StructureGraph
                    frameless
                    heightClass="h-[320px]"
                    nodes={previewGraph.nodes}
                    edges={previewGraph.edges}
                  />
                ) : (
                  <div className="grid gap-1.5">
                    {previewGroups.map(([kind, names]) => (
                      <div key={kind} className="flex flex-wrap items-center gap-1.5">
                        <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] font-semibold uppercase">
                          {kind} ({names.length})
                        </span>
                        {names.map((name) => (
                          <span key={name} className="font-mono text-[11px] text-muted-foreground">
                            {name}
                          </span>
                        ))}
                      </div>
                    ))}
                  </div>
                )}
              </div>
            ) : null}
          </div>
        ) : null}

        <DialogFooter>
          {step ? (
            <span className="mr-auto self-center text-xs text-muted-foreground">
              {t("bundles.install.step", { index: step.index + 1, count: step.count })}
            </span>
          ) : null}
          <Button variant="outline" onClick={onClose}><X />
            {t("settings.cancel")}
          </Button>
          {step && step.index > 0 ? (
            <Button variant="outline" onClick={() => step.onPrevious(form)}><ChevronLeft />
              {t("apps.wizard.previous")}
            </Button>
          ) : null}
          <Button disabled={submitting || missingRequired} onClick={() => onSubmit(form)}>
            {step ? null : <Rocket className="mr-1 h-4 w-4" />}
            {submitting ? "Installing..." : (submitLabel ?? "Install")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
