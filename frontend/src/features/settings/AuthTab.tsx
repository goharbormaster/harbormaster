import { Plus, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { useT } from "@/i18n";
import { GroupSelect } from "./fields";
import type { SettingsShape } from "./types";

type AuthValue = NonNullable<SettingsShape["auth"]>;

/**
 * Settings → Authentication & Groups: bearer-token / default groups and
 * the external → local group mapping editor.
 */
export function AuthTab({
  value,
  onChange,
  groups,
  canWrite,
}: {
  value: AuthValue | undefined;
  onChange: (next: AuthValue) => void;
  groups: string[];
  canWrite: boolean;
}) {
  const { t } = useT();
  const v = value ?? {};
  const mappings = v.groupMappings || [];
  const setMappings = (next: AuthValue["groupMappings"]) => onChange({ ...v, groupMappings: next });
  return (
    <div className="grid gap-4">
      <div className="rounded-lg border p-3">
        <div className="mb-1 text-sm font-semibold">{t("settings.auth.roles.summary.title")}</div>
        <p className="text-sm text-muted-foreground">{t("settings.auth.roles.summary.body")}</p>
      </div>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field
          label={t("settings.bearer.token.group")}
          hint={t("settings.role.granted.to.the.static.api")}
        >
          <GroupSelect
            value={v.tokenGroup || ""}
            onChange={(tokenGroup) => onChange({ ...v, tokenGroup })}
            groups={groups}
            placeholder="admin"
            ariaLabel={t("settings.bearer.token.group")}
          />
        </Field>
        <Field
          label={t("settings.default.group.unmapped.users")}
          hint={t("settings.applies.to.oidc.ldap.users.whose")}
        >
          <GroupSelect
            value={v.defaultGroup || ""}
            onChange={(defaultGroup) => onChange({ ...v, defaultGroup })}
            groups={groups}
            placeholder="user"
            ariaLabel={t("settings.default.group.unmapped.users")}
          />
        </Field>
      </div>
      <div className="grid gap-2 rounded-lg border p-3">
        <div className="flex items-start justify-between gap-3">
          <div>
            <div className="text-sm font-semibold">{t("settings.group.mapping")}</div>
            <p className="text-xs text-muted-foreground">{t("settings.group.mapping.hint")}</p>
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            disabled={!canWrite}
            onClick={() => setMappings([...mappings, { external: "", local: "" }])}
          >
            <Plus className="mr-1 h-4 w-4" />
            {t("settings.group.mapping.add")}
          </Button>
        </div>
        {mappings.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t("settings.group.mapping.empty")}</p>
        ) : (
          mappings.map((row, i) => {
            const update = (patch: { external?: string; local?: string }) => {
              const next = [...mappings];
              next[i] = { ...next[i], ...patch };
              setMappings(next);
            };
            return (
              <div key={i} className="flex items-center gap-2">
                <Input
                  className="flex-1"
                  value={row.external || ""}
                  placeholder="keycloak-admins"
                  aria-label={t("settings.group.mapping.external")}
                  onChange={(e) => update({ external: e.target.value })}
                />
                <span className="text-muted-foreground" aria-hidden="true">
                  →
                </span>
                <div className="flex-1">
                  <Select value={row.local || ""} onValueChange={(next) => update({ local: next ?? "" })}>
                    <SelectTrigger className="w-full" aria-label={t("settings.group.mapping.local")}>
                      <SelectValue placeholder={t("settings.group.mapping.pick")} />
                    </SelectTrigger>
                    <SelectContent>
                      {groups.map((name) => (
                        <SelectItem key={name} value={name}>
                          {name}
                        </SelectItem>
                      ))}
                      {row.local && !groups.includes(row.local) ? (
                        <SelectItem value={row.local}>{row.local}</SelectItem>
                      ) : null}
                    </SelectContent>
                  </Select>
                </div>
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  aria-label={t("settings.group.mapping.remove")}
                  onClick={() => setMappings(mappings.filter((_, j) => j !== i))}
                >
                  <X className="h-4 w-4" />
                </Button>
              </div>
            );
          })
        )}
      </div>
    </div>
  );
}
