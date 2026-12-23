import { useState } from "react";
import { Plus, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useT } from "@/i18n";
import type { SchemaField as SchemaFieldDef } from "@/lib/deploy";
import { FieldHint } from "@/components/Field";
import { SchemaField } from "@/components/SchemaField";
import { TemplateEditor } from "@/components/TemplateEditor";

/**
 * Shared types for barrelman scope configuration: one scope's own
 * settings (enabled flag, per-barrelman connection configs, routing
 * rules). Scopes are unique — there is no inheritance between
 * them: this form shows and saves exactly one scope's settings,
 * and a scope delivers only through barrelmen it added here.
 */
export interface BarrelmanRuleShape {
  name?: string;
  events?: string[];
  actions?: string[];
  minSeverity?: string;
  clusters?: string[];
  domains?: string[];
  targets?: string[];
}

export interface BarrelmanScopeConfigShape {
  enabled?: boolean;
  configs?: Record<string, Record<string, string>>;
  rules?: BarrelmanRuleShape[];
  reminderIntervalMinutes?: number;
}

export interface BarrelmanScopeResponse extends BarrelmanScopeConfigShape {
  scope?: string;
  clusterId?: string;
  domain?: string;
}

/**
 * True job actions as shown in the Jobs view — the rule Actions
 * filter offers these (plus any custom value already stored on a
 * rule). Operational (non-job) events — autoscaler.*, app.uninstalled,
 * pluto.scan-completed, auth.login-failed, cluster.*, plugin.*, … —
 * are selected directly in the events dropdown, so their action
 * values (autoscaler, uninstall, login, …) are deliberately not
 * listed here; the backend still matches them when a stored rule
 * names them.
 */
export const BARRELMAN_JOB_ACTIONS = [
  "deploy",
  "destroy",
  "clean",
  "reconfigure",
  "add-node",
  "remove-node",
  "start",
  "stop",
  "install",
  "update",
  "k8s-upgrade",
  "vuln-scan",
];

/** Every operational event HarborMaster dispatches to barrelmen. */
const KNOWN_RULE_EVENTS = [
  "app.install-failed",
  "app.installed",
  "app.uninstalled",
  "app.updated",
  "auth.locked-out",
  "auth.login-failed",
  "autoscaler.scale-down",
  "autoscaler.scale-up",
  "baremetal.host-added",
  "baremetal.host-removed",
  "barrelman.delivery-failed",
  "cluster.created",
  "cluster.degraded",
  "cluster.deleted",
  "cluster.imported",
  "cluster.power-off",
  "cluster.power-on",
  "cluster.recovered",
  "cluster.settings-updated",
  "dns.record-created",
  "dns.record-deleted",
  "dns.zone-created",
  "dns.zone-deleted",
  "domain.created",
  "domain.deleted",
  "group.created",
  "group.deleted",
  "group.updated",
  "job.*",
  "job.cancelled",
  "job.completed",
  "job.failed",
  "job.started",
  "network.pool-created",
  "network.pool-deleted",
  "node.cordon",
  "node.drain",
  "node.remove",
  "node.uncordon",
  "oidc.mapping-updated",
  "plugin.installed",
  "plugin.removed",
  "pluto.scan-completed",
  "quartermaster.credential-created",
  "quartermaster.credential-deleted",
  "quartermaster.credential-due",
  "quartermaster.credential-rotated",
  "settings.updated",
  "token.created",
  "token.revoked",
  "user.created",
  "user.deleted",
  "user.updated",
  "vuln.scan-completed",
];

// One wildcard per event category (job.*, app.*, ...), sorted.
const EVENT_CATEGORIES = [
  ...new Set(KNOWN_RULE_EVENTS.map((e) => e.split(".")[0])),
].sort();

const JOB_STATES = ["started", "completed", "failed", "cancelled"];

/** Stored rule events -> the editor's event dropdown value. */
function ruleEventValue(rule: BarrelmanRuleShape): string {
  const e = (rule.events?.[0] ?? "").trim();
  if (!e) return "__all__";
  if (KNOWN_RULE_EVENTS.includes(e)) return e;
  // Action-qualified patterns ("deploy.failed", "install.*") fold
  // into the job-state + actions dimensions for editing; the
  // backend keeps honoring the stored pattern forms via the API.
  const state = e.split(".").pop() ?? "";
  if (JOB_STATES.includes(state)) return `job.${state}`;
  if (e.endsWith(".*")) return e;
  return "__all__";
}

/** Stored rule actions, deriving from an action-qualified event pattern when unset. */
function ruleActionsValue(rule: BarrelmanRuleShape): string[] {
  if (rule.actions?.length) return rule.actions;
  const e = (rule.events?.[0] ?? "").trim();
  if (e && !e.startsWith("job.") && !e.startsWith("autoscaler.")) {
    const action = e.split(".")[0];
    if (action && action !== "*") return [action];
  }
  return [];
}

export interface BarrelmanInfoShape {
  name: string;
  os?: string;
  arch?: string;
  path?: string;
  sizeBytes?: number;
  description?: string;
  schema?: SchemaFieldDef[];
  builtin?: boolean;
  configuredScopes?: string[];
}

/**
 * Editor for one barrelman scope's own settings: enable toggle,
 * "add a barrelman to this scope" picker + per-barrelman connection
 * fields, message templates, and routing rules. Controlled — the
 * parent owns loading/saving. With `restrictToScope`,
 * cluster/domain rule filters are hidden because the scope itself
 * pins the alert origin.
 */
export function BarrelmanScopeEditor({
  value,
  onChange,
  barrelmen,
  canWrite,
  restrictToScope = true,
  onTest,
  testingName,
}: {
  value: BarrelmanScopeConfigShape;
  onChange: (v: BarrelmanScopeConfigShape) => void;
  barrelmen: BarrelmanInfoShape[];
  canWrite: boolean;
  restrictToScope?: boolean;
  onTest?: (name: string) => void;
  testingName?: string | null;
}) {
  const { t } = useT();
  // __all__ stays on top; then one wildcard per category followed by its
  // (sorted) events - the same list feeds the trigger and the item list.
  const eventOptions = [
    { value: "__all__", label: t("settings.barrelmen.allEvents") },
    ...EVENT_CATEGORIES.flatMap((cat) => [
      { value: `${cat}.*`, label: `${cat}.*` },
      ...KNOWN_RULE_EVENTS.filter((e) => e.startsWith(cat + ".") && !e.endsWith(".*")).map(
        (e) => ({ value: e, label: e }),
      ),
    ]),
  ];
  const [addName, setAddName] = useState("");

  const configs = value.configs ?? {};
  const setConfig = (name: string, key: string, v: string) =>
    onChange({
      ...value,
      configs: { ...configs, [name]: { ...(configs[name] ?? {}), [key]: v } },
    });
  const addBarrelman = (name: string) => {
    if (!name || configs[name]) return;
    onChange({ ...value, configs: { ...configs, [name]: {} } });
    setAddName("");
  };
  const removeBarrelman = (name: string) => {
    const next = { ...configs };
    delete next[name];
    onChange({ ...value, configs: next });
  };

  const rules = value.rules ?? [];
  const updateRule = (idx: number, patch: Partial<BarrelmanRuleShape>) =>
    onChange({ ...value, rules: rules.map((r, i) => (i === idx ? { ...r, ...patch } : r)) });
  const removeRule = (idx: number) =>
    onChange({ ...value, rules: rules.filter((_, i) => i !== idx) });

  const inScope = barrelmen.filter((b) => configs[b.name] !== undefined);
  const addable = barrelmen.filter((b) => configs[b.name] === undefined);

  return (
    <div className="grid gap-4">
      <label className="flex cursor-pointer items-center gap-2 text-sm font-medium">
        <Checkbox
          checked={Boolean(value.enabled)}
          disabled={!canWrite}
          onCheckedChange={(v) => onChange({ ...value, enabled: v === true })}
        />
        {t("barrelmen.scopeEnabled")}
      </label>
      <p className="text-xs text-muted-foreground">{t("barrelmen.scopeHint")}</p>

      <div className="grid max-w-xs gap-1.5">
        <div className="flex min-h-5 items-center gap-1.5">
          <Label>{t("barrelmen.reminderInterval")}</Label>
          <FieldHint lines={[t("barrelmen.reminderHint")]} />
        </div>
        <Input
          type="number"
          min={0}
          max={10080}
          disabled={!canWrite}
          value={String(value.reminderIntervalMinutes ?? 0)}
          onChange={(e) => {
            const n = parseInt(e.target.value, 10);
            onChange({ ...value, reminderIntervalMinutes: Number.isFinite(n) && n > 0 ? n : 0 });
          }}
        />
        <p className="text-xs text-muted-foreground">{t("barrelmen.reminderHint")}</p>
      </div>

      <div className="grid gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <h4 className="text-sm font-semibold">{t("barrelmen.inScope")}</h4>
          {addable.length > 0 ? (
            <div className="ml-auto flex items-center gap-2">
              <Select
                value={addName}
                items={addable.map((b) => ({ value: b.name, label: b.name }))}
                disabled={!canWrite}
                onValueChange={(v) => setAddName(v ?? "")}
              >
                <SelectTrigger className="w-44" aria-label={t("barrelmen.addBarrelman")}>
                  <SelectValue placeholder={t("barrelmen.addBarrelman")} />
                </SelectTrigger>
                <SelectContent>
                  {addable.map((b) => (
                    <SelectItem key={b.name} value={b.name}>
                      {b.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={!canWrite || !addName}
                onClick={() => addBarrelman(addName)}
              >
                <Plus className="mr-1 h-3.5 w-3.5" />
                {t("barrelmen.addToScope")}
              </Button>
            </div>
          ) : null}
        </div>

        {inScope.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t("barrelmen.noBarrelmenInScope")}</p>
        ) : null}

        {inScope.map((b) => {
          const own = configs[b.name] ?? {};
          return (
            <section key={b.name} className="rounded-lg border p-4">
              <div className="mb-3 flex flex-wrap items-center gap-2">
                <strong>{b.name}</strong>
                {b.builtin ? (
                  <span className="rounded-full bg-accent px-2 py-0.5 text-[10px] font-semibold text-accent-foreground">
                    {t("settings.barrelmen.builtin")}
                  </span>
                ) : null}
                <div className="ml-auto flex gap-1.5">
                  {onTest ? (
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={!canWrite || !value.enabled || testingName === b.name}
                      onClick={() => onTest(b.name)}
                    >
                      {t("settings.barrelmen.test")}
                    </Button>
                  ) : null}
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    disabled={!canWrite}
                    onClick={() => removeBarrelman(b.name)}
                  >
                    <X className="mr-1 h-3.5 w-3.5" />
                    {t("barrelmen.removeFromScope")}
                  </Button>
                </div>
              </div>
              {(b.schema ?? []).length > 0 ? (
                <div className="grid gap-3 sm:grid-cols-2">
                  {(b.schema ?? []).map((f) => (
                    <SchemaField
                      key={f.key}
                      field={f}
                      kind="additional"
                      value={own[f.key] ?? ""}
                      disabled={!canWrite}
                      onChange={(v) => setConfig(b.name, f.key, v)}
                    />
                  ))}
                </div>
              ) : null}
              <div className="mt-3 grid gap-1.5">
                <Label>{t("settings.barrelmen.template")}</Label>
                <TemplateEditor
                  value={own.template ?? ""}
                  disabled={!canWrite}
                  ariaLabel={`${t("settings.barrelmen.template")} — ${b.name}`}
                  placeholder={"[{{ .Severity | upper }}] {{ .Title }}\n{{ .Body }}"}
                  onChange={(v) => setConfig(b.name, "template", v)}
                />
                <p className="text-xs text-muted-foreground">
                  {t("settings.barrelmen.templateHint")}
                </p>
              </div>
            </section>
          );
        })}
      </div>

      <section className="rounded-lg border p-4">
        <div className="mb-3 flex items-center justify-between gap-2">
          <h4 className="text-sm font-semibold">{t("settings.barrelmen.rules")}</h4>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={!canWrite}
            onClick={() =>
              onChange({
                ...value,
                rules: [
                  ...rules,
                  { name: "", events: ["job.failed"], minSeverity: "warning", clusters: [], domains: [], targets: ["log"] },
                ],
              })
            }
          >
            <Plus className="mr-1 h-4 w-4" />
            {t("settings.barrelmen.addRule")}
          </Button>
        </div>
        {rules.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t("settings.barrelmen.noRules")}</p>
        ) : null}
        <div className="grid gap-3">
          {rules.map((rule, idx) => (
            <div key={idx} className="grid gap-2 rounded-lg border p-3 sm:grid-cols-2">
              <div className="grid gap-1.5">
                <Label>{t("settings.barrelmen.ruleName")}</Label>
                <Input
                  value={rule.name || ""}
                  disabled={!canWrite}
                  placeholder="job-failures"
                  onChange={(e) => updateRule(idx, { name: e.target.value })}
                />
              </div>
              <div className="grid gap-1.5">
                <Label>{t("settings.barrelmen.event")}</Label>
                <Select
                  value={ruleEventValue(rule)}
                  items={eventOptions}
                  disabled={!canWrite}
                  onValueChange={(v) =>
                    updateRule(idx, { events: !v || v === "__all__" ? [] : [v] })
                  }
                >
                  <SelectTrigger className="w-full" aria-label={t("settings.barrelmen.event")}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {eventOptions.map((o) => (
                      <SelectItem key={o.value} value={o.value}>
                        {o.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="sm:col-span-2">
                <Label>{t("barrelmen.actions")}</Label>
                <div className="mt-1.5 flex flex-wrap gap-x-4 gap-y-1.5">
                  {Array.from(new Set([...BARRELMAN_JOB_ACTIONS, ...ruleActionsValue(rule)])).map(
                    (action) => (
                      <label key={action} className="flex items-center gap-1.5 font-mono text-sm">
                        <Checkbox
                          checked={ruleActionsValue(rule).includes(action)}
                          disabled={!canWrite}
                          aria-label={action}
                          onCheckedChange={(v) => {
                            const actions = new Set(ruleActionsValue(rule));
                            if (v === true) actions.add(action);
                            else actions.delete(action);
                            updateRule(idx, { actions: [...actions] });
                          }}
                        />
                        {action}
                      </label>
                    ),
                  )}
                </div>
                <p className="mt-1 text-[11px] text-muted-foreground">
                  {t("barrelmen.actionsHint")}
                </p>
              </div>
              {/* Severity and cluster filters share one explicit row so they
                  always stay parallel. */}
              <div className="grid items-start gap-3 sm:col-span-2 sm:grid-cols-2">
                <div className="grid gap-1.5">
                  <Label>{t("settings.barrelmen.minSeverity")}</Label>
                  <Select
                    value={rule.minSeverity || "info"}
                    items={[
                      { value: "info", label: "info" },
                      { value: "warning", label: "warning" },
                      { value: "critical", label: "critical" },
                    ]}
                    disabled={!canWrite}
                    onValueChange={(v) => v !== null && updateRule(idx, { minSeverity: v })}
                  >
                    <SelectTrigger className="w-full" aria-label={t("settings.barrelmen.minSeverity")}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="info">info</SelectItem>
                      <SelectItem value="warning">warning</SelectItem>
                      <SelectItem value="critical">critical</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                {!restrictToScope ? (
                  <div className="grid gap-1.5">
                    <Label>{t("settings.barrelmen.clusters")}</Label>
                    <Input
                      value={(rule.clusters ?? []).join(", ")}
                      disabled={!canWrite}
                      placeholder="edge-01, prod-1"
                      onChange={(e) =>
                        updateRule(idx, {
                          clusters: e.target.value.split(",").map((s) => s.trim()).filter(Boolean),
                        })
                      }
                    />
                    <p className="text-[11px] text-muted-foreground">
                      {t("settings.barrelmen.clustersHint")}
                    </p>
                  </div>
                ) : null}
              </div>
              {!restrictToScope ? (
                <>
                  <div className="grid gap-1.5">
                    <Label>{t("barrelmen.domains")}</Label>
                    <Input
                      value={(rule.domains ?? []).join(", ")}
                      disabled={!canWrite}
                      placeholder="prod, k8s.local"
                      onChange={(e) =>
                        updateRule(idx, {
                          domains: e.target.value.split(",").map((s) => s.trim()).filter(Boolean),
                        })
                      }
                    />
                    <p className="text-[11px] text-muted-foreground">{t("barrelmen.domainsHint")}</p>
                  </div>
                </>
              ) : null}
              <div className="sm:col-span-2">
                <Label>{t("settings.barrelmen.targets")}</Label>
                <div className="mt-1.5 flex flex-wrap gap-x-4 gap-y-1.5">
                  {barrelmen.map((b) => (
                    <label key={b.name} className="flex items-center gap-1.5 text-sm">
                      <Checkbox
                        checked={(rule.targets ?? []).includes(b.name)}
                        disabled={!canWrite}
                        aria-label={b.name}
                        onCheckedChange={(v) => {
                          const targets = new Set(rule.targets ?? []);
                          if (v === true) targets.add(b.name);
                          else targets.delete(b.name);
                          updateRule(idx, { targets: [...targets] });
                        }}
                      />
                      {b.name}
                    </label>
                  ))}
                </div>
              </div>
              <div className="flex justify-end sm:col-span-2">
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  disabled={!canWrite}
                  onClick={() => removeRule(idx)}
                >
                  <X className="mr-1 h-4 w-4" />
                  {t("settings.barrelmen.removeRule")}
                </Button>
              </div>
            </div>
          ))}
        </div>
      </section>
    </div>
  );
}
