import { useState } from "react";
import { Eye, Pencil, Plus, Search, Trash2, X, Save } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import { useT } from "@/i18n";
import { isProvisioningManagedApp, requirementGroups, type CatalogApp } from "@/lib/apps";
import type { InstallAppSpec } from "@/lib/deploy";
import { AppFieldInput } from "@/features/clusters/AppFieldInputs";
import { YamlEditor } from "@/components/YamlEditor";

/**
 * App-set editor shared by the create-cluster view and the blueprint
 * editor. Mirrors the cluster Apps tab: the selected apps (with fields and
 * values badges, editable through a configure dialog like the install
 * modal) plus the remaining catalog to add from.
 */
export function AppSetPicker({
  apps,
  value,
  onChange,
  disabled,
}: {
  apps?: CatalogApp[];
  value: InstallAppSpec[];
  onChange: (next: InstallAppSpec[]) => void;
  disabled?: boolean;
}) {
  const { t } = useT();
  const [editingId, setEditingId] = useState<string | null>(null);
  const [draftReadOnly, setDraftReadOnly] = useState(false);
  const [draft, setDraft] = useState<InstallAppSpec | null>(null);
  const [search, setSearch] = useState("");

  const list = apps ?? [];
  const byId = new Map(list.map((a) => [a.id, a]));
  const selectedIds = new Set(value.map((v) => v.appId));
  const q = search.trim().toLowerCase();
  const available = list.filter(
    (a) =>
      !isProvisioningManagedApp(a) &&
      // CSI drivers and GPU operators are chosen in the runtime
      // pickers (create form / Cluster Settings), not the app set.
      !["csi", "gpu"].includes(String(a.type || "").trim().toLowerCase()) &&
      !selectedIds.has(a.id) &&
      (!q ||
        [a.name, a.id, a.category, a.description]
          .map((v) => String(v ?? "").toLowerCase())
          .join(" ")
          .includes(q)),
  );

  const add = (app: CatalogApp) => {
    const next = [...value];
    const present = new Set(next.map((v) => v.appId));
    const addOne = (a: CatalogApp) => {
      if (present.has(a.id)) return;
      present.add(a.id); // guards requirement cycles
      // Required dependencies first (any-of groups: first alternative,
      // matching the installer's preference order).
      for (const group of requirementGroups(a)) {
        const dep = group.map((id) => byId.get(id)).find(Boolean);
        if (dep) addOne(dep);
      }
      const fields: Record<string, string> = {};
      for (const f of a.fields ?? []) fields[f.key] = f.default ?? "";
      next.push({ appId: a.id, fields, valuesYaml: a.defaultValues ?? "" });
    };
    addOne(app);
    onChange(next);
  };
  const remove = (id: string) => onChange(value.filter((v) => v.appId !== id));
  const openApp = (spec: InstallAppSpec, readOnly: boolean) => {
    setEditingId(spec.appId);
    setDraftReadOnly(readOnly);
    setDraft({ ...spec, fields: { ...(spec.fields ?? {}) } });
  };
  const closeEdit = () => {
    setEditingId(null);
    setDraft(null);
    setDraftReadOnly(false);
  };
  const saveDraft = () => {
    if (!editingId || !draft) return;
    onChange(value.map((v) => (v.appId === editingId ? draft : v)));
    closeEdit();
  };
  const editingApp = editingId ? byId.get(editingId) : undefined;
  // Required fields left empty block saving the app configuration.
  const draftMissingKeys = new Set(
    (editingApp?.fields ?? [])
      .filter(
        (f) =>
          f.required && !(((draft?.fields ?? {})[f.key] ?? f.default ?? "").trim()),
      )
      .map((f) => f.key),
  );

  return (
    <div className="grid gap-3">
      {/* Selected apps: the "installed applications" side of the tab. */}
      <div className="rounded-md border">
        {value.length === 0 ? (
          <p className="p-3 text-sm text-muted-foreground">{t("apps.picker.empty")}</p>
        ) : (
          <ul className="divide-y">
            {value.map((spec) => {
              const app = byId.get(spec.appId);
              const valuesLines = (spec.valuesYaml ?? "")
                .split("\n")
                .filter((l) => l.trim()).length;
              return (
                <li key={spec.appId} className="flex flex-wrap items-center gap-2 px-3 py-2">
                  <span className="min-w-[10rem] flex-1 truncate text-sm font-medium">
                    {app?.name ?? spec.appId}
                  </span>
                  <span className="text-xs text-muted-foreground">{app?.category}</span>
                  <span className="rounded-full bg-muted px-2 py-0.5 text-[11px]">
                    {t("apps.picker.fields", { count: Object.keys(spec.fields ?? {}).length })}
                  </span>
                  <span className="rounded-full bg-muted px-2 py-0.5 text-[11px]">
                    {t("apps.picker.values", { count: valuesLines })}
                  </span>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => openApp(spec, true)}
                  >
                    <Eye className="mr-1 h-3.5 w-3.5" />
                    {t("apps.picker.view")}
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={disabled}
                    onClick={() => openApp(spec, false)}
                  >
                    <Pencil className="mr-1 h-3.5 w-3.5" />
                    {t("apps.picker.configure")}
                  </Button>
                  <Button
                    size="sm"
                    variant="ghost"
                    className="text-destructive"
                    disabled={disabled}
                    aria-label={t("apps.picker.remove")}
                    onClick={() => remove(spec.appId)}
                  >
                    <Trash2 className="h-3.5 w-3.5" />
                  </Button>
                </li>
              );
            })}
          </ul>
        )}
      </div>

      {/* Remaining catalog: the "available" side of the tab. */}
      <div className="relative">
        <Search className="pointer-events-none absolute top-1/2 left-2.5 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
        <Input
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder={t("apps.picker.search")}
          aria-label={t("apps.picker.search")}
          className="pl-8"
        />
      </div>
      <div className="grid max-h-56 gap-1 overflow-y-auto rounded-md border p-2">
        {available.map((a) => (
          <div key={a.id} className="flex items-center gap-2 rounded px-1.5 py-1 text-sm hover:bg-accent">
            <span className="min-w-0 flex-1 truncate">{a.name}</span>
            <span className="shrink-0 text-xs text-muted-foreground">{a.category}</span>
            <Button size="sm" variant="outline" disabled={disabled} onClick={() => add(a)}>
              <Plus className="mr-1 h-3.5 w-3.5" />
              {t("apps.picker.add")}
            </Button>
          </div>
        ))}
        {available.length === 0 ? (
          <p className="p-2 text-sm text-muted-foreground">{t("apps.picker.no.more")}</p>
        ) : null}
      </div>

      {/* Configure dialog: declared fields + values YAML, like the install modal. */}
      <Dialog open={!!editingId} onOpenChange={(v) => (v ? null : closeEdit())}>
        <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{editingApp?.name ?? editingId}</DialogTitle>
          </DialogHeader>
          {draft ? (
            <div className="grid gap-3">
              {(editingApp?.fields ?? []).map((f) => (
                <AppFieldInput
                  key={f.key}
                  field={f}
                  value={(draft.fields ?? {})[f.key] ?? f.default ?? ""}
                  disabled={draftReadOnly}
                  invalid={draftMissingKeys.has(f.key)}
                  onChange={(v) =>
                    setDraft({ ...draft, fields: { ...(draft.fields ?? {}), [f.key]: v } })
                  }
                />
              ))}
              <div className="grid gap-1.5">
                <Label>{t("apps.helm.values.override.values.yaml")}</Label>
                <YamlEditor
                  value={draft.valuesYaml ?? ""}
                  onChange={(v) => setDraft({ ...draft, valuesYaml: v })}
                  readOnly={draftReadOnly}
                  ariaLabel={t("apps.helm.values.override.values.yaml")}
                  className="min-h-[260px]"
                />
              </div>
            </div>
          ) : null}
          <DialogFooter>
            <Button variant="outline" onClick={closeEdit}><X />
              {draftReadOnly ? t("common.close") : t("settings.cancel")}
            </Button>
            {draftReadOnly ? null : (
              <Button disabled={draftMissingKeys.size > 0} onClick={saveDraft}><Save />
                {t("blueprints.save")}
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
