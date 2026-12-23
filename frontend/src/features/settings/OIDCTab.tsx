import { useState } from "react";
import { Field } from "@/components/Field";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { StringListField } from "@/components/SchemaField";
import { useT } from "@/i18n";
import { splitList } from "@/lib/utils";
import { joinList, ToggleRow } from "./fields";
import { OIDC_PRESETS, presetLabel } from "./presets";
import type { SettingsShape } from "./types";

type OIDCValue = NonNullable<SettingsShape["oidc"]>;

/**
 * Settings → OIDC Provider (SSO): provider preset, issuer/client settings,
 * claims, scopes and the require-mapped-role toggle.
 */
export function OIDCTab({
  value,
  onChange,
}: {
  value: OIDCValue | undefined;
  onChange: (next: OIDCValue) => void;
}) {
  const { t } = useT();
  const [preset, setPreset] = useState("custom");
  // Raw comma-list text for the scopes field (split only on save), so
  // spaces and commas remain typeable while editing.
  const [scopesText, setScopesText] = useState(() => joinList(value?.scopes));
  const v = value ?? {};
  const resolvedPreset = OIDC_PRESETS[preset] || OIDC_PRESETS.custom;
  const applyPreset = (name: string) => {
    setPreset(name);
    const p = OIDC_PRESETS[name] || OIDC_PRESETS.custom;
    setScopesText(p.scopes);
    onChange({ ...v, groupsClaim: p.groupsClaim });
  };
  const set = (patch: OIDCValue) => onChange({ ...v, ...patch });

  return (
    <div>
      <div className="grid items-start gap-3 sm:grid-cols-2">
        <Field label={t("settings.provider.preset")} hint={resolvedPreset.hint}>
          <Select
            value={preset}
            items={Object.keys(OIDC_PRESETS).map((k) => ({ value: k, label: presetLabel(k, t) }))}
            onValueChange={(next) => next && applyPreset(next)}
          >
            <SelectTrigger className="w-full" aria-label={t("settings.provider.preset")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {Object.keys(OIDC_PRESETS).map((k) => (
                <SelectItem key={k} value={k}>
                  {presetLabel(k, t)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field
          label={t("settings.issuer.url")}
          hint={t("settings.discovery.well.known.openid.configuration.is")}
        >
          <Input
            value={v.issuerURL || ""}
            placeholder={resolvedPreset.issuerPlaceholder}
            aria-label={t("settings.issuer.url")}
            onChange={(e) => set({ issuerURL: e.target.value })}
          />
        </Field>
        <Field label={t("settings.client.id")} hint={t("settings.client.id.hint")}>
          <Input
            value={v.clientID || ""}
            placeholder="harbormaster"
            aria-label={t("settings.client.id")}
            onChange={(e) => set({ clientID: e.target.value })}
          />
        </Field>
        <Field
          label={t("settings.client.secret.write.only")}
          hint={t("settings.stored.in.settings.json.0600.never")}
        >
          <Input
            type="password"
            autoComplete="new-password"
            value={v.clientSecret || ""}
            placeholder={t("common.leave.redacted.value.to.keep.existing")}
            aria-label={t("settings.client.secret.write.only")}
            onChange={(e) => set({ clientSecret: e.target.value })}
          />
        </Field>
        <Field
          label={t("settings.redirect.url.optional")}
          hint={t("settings.register.this.exact.uri.with.the")}
        >
          <Input
            value={v.redirectURL || ""}
            placeholder={t("common.derived.scheme.host.auth.callback")}
            aria-label={t("settings.redirect.url.optional")}
            onChange={(e) => set({ redirectURL: e.target.value })}
          />
        </Field>
        <Field
          label={t("settings.groups.claim.name")}
          hint={t("settings.id.token.userinfo.claim.carrying.group")}
        >
          <Input
            value={v.groupsClaim || ""}
            placeholder="groups"
            aria-label={t("settings.groups.claim.name")}
            onChange={(e) => set({ groupsClaim: e.target.value })}
          />
        </Field>
        <Field
          label={t("settings.username.claim")}
          hint={t("settings.falls.back.to.email.then.name")}
        >
          <Input
            value={v.usernameClaim || ""}
            placeholder="preferred_username"
            aria-label={t("settings.username.claim")}
            onChange={(e) => set({ usernameClaim: e.target.value })}
          />
        </Field>
        <Field
          label={t("settings.prompt.parameter")}
          hint={t("settings.e.g.select.account.login.consent")}
        >
          <Input
            value={v.prompt || ""}
            placeholder="(provider default)"
            aria-label={t("settings.prompt.parameter")}
            onChange={(e) => set({ prompt: e.target.value })}
          />
        </Field>
      </div>
      <div className="mt-3">
        <StringListField
          field={{
            key: "scopes",
            label: t("settings.scopes.comma.separated"),
            type: "stringlist",
            placeholder: "openid",
          }}
          labelText={t("settings.scopes.comma.separated")}
          value={scopesText}
          onChange={(next) => {
            setScopesText(next);
            onChange({ ...v, scopes: splitList(next) });
          }}
        />
      </div>
      <ToggleRow
        checked={Boolean(v.requireMappedRole)}
        title={t("settings.require.a.mapped.role")}
        sub={t("settings.deny.oidc.logins.whose.groups.map")}
        onCheckedChange={(requireMappedRole) => set({ requireMappedRole })}
      />
    </div>
  );
}
