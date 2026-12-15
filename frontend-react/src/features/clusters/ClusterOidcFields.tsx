import { useMemo } from "react";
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
import type { CatalogApp } from "@/lib/apps";
import { AppFieldsForm } from "@/features/clusters/AppFieldInputs";
import type { ClusterOIDCSpec } from "@/lib/deploy";

const PROVIDER_NONE = "__manual__";
/** Core keys bound to the standard OIDC fields (not providerFields). */
const CORE_KEYS = new Set(["issuerUrl", "clientId"]);

/**
 * Apiserver OIDC settings block shared by the create-cluster form
 * and the per-cluster Cluster Settings tab. When builtin oidc-type
 * provider apps are supplied, a provider picker renders the
 * selected provider's schema fields: issuerUrl/clientId map onto
 * the standard fields, extras land in providerFields. Values apply
 * at kubeadm init time (deploy / apply-now re-bootstrap).
 */
export function ClusterOidcFields({
  value,
  onChange,
  disabled,
  providers,
}: {
  value: ClusterOIDCSpec;
  onChange: (patch: Partial<ClusterOIDCSpec>) => void;
  disabled?: boolean;
  providers?: CatalogApp[];
}) {
  const { t } = useT();
  const providerList = useMemo(
    () =>
      (providers ?? []).filter(
        (a) => String(a.type || "").trim().toLowerCase() === "oidc",
      ),
    [providers],
  );
  const selected = providerList.find((a) => a.id === value.providerAppId);
  const providerOptions = useMemo(
    () => [
      { value: PROVIDER_NONE, label: t("cluster.oidc.provider.none") },
      ...providerList.map((p) => ({ value: p.id, label: p.name || p.id })),
    ],
    [providerList, t],
  );

  const field = (
    label: string,
    key: keyof ClusterOIDCSpec,
    placeholder: string,
  ) => (
    <div className="grid gap-1.5">
      <Label>{label}</Label>
      <Input
        value={String(value[key] ?? "")}
        placeholder={placeholder}
        disabled={disabled || !value.enabled}
        aria-label={label}
        onChange={(e) => onChange({ [key]: e.target.value } as Partial<ClusterOIDCSpec>)}
      />
    </div>
  );

  const pickProvider = (raw: string | null) => {
    const id = !raw || raw === PROVIDER_NONE ? "" : raw;
    const app = providerList.find((a) => a.id === id);
    const patch: Partial<ClusterOIDCSpec> = { providerAppId: id, providerFields: {} };
    if (app) {
      for (const f of app.fields ?? []) {
        if (f.key === "clientId" && !value.clientId && f.default) {
          patch.clientId = f.default;
        }
        if (!CORE_KEYS.has(f.key) && f.default) {
          patch.providerFields = { ...patch.providerFields, [f.key]: f.default };
        }
      }
    }
    onChange(patch);
  };

  const setProviderField = (key: string, v: string) =>
    onChange({
      providerFields: { ...(value.providerFields ?? {}), [key]: v },
    });

  const schemaField = (key: string) =>
    selected?.fields?.find((f) => f.key === key);

  return (
    <div className="grid gap-3">
      <h4 className="text-sm font-semibold">{t("cluster.oidc.section")}</h4>
      <p className="text-xs text-muted-foreground">{t("cluster.oidc.section.hint")}</p>
      <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
        <Checkbox
          checked={value.enabled}
          disabled={disabled}
          aria-label={t("cluster.oidc.enable")}
          onCheckedChange={(checked) => onChange({ enabled: checked === true })}
        />
        {t("cluster.oidc.enable")}
      </label>
      {providerList.length > 0 ? (
        <div className="grid gap-1.5">
          <Label>{t("cluster.oidc.provider")}</Label>
          <Select
            value={value.providerAppId || PROVIDER_NONE}
            items={providerOptions}
            disabled={disabled || !value.enabled}
            onValueChange={pickProvider}
          >
            <SelectTrigger className="w-full" aria-label={t("cluster.oidc.provider")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {providerOptions.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {o.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      ) : null}
      <div className="grid gap-3 sm:grid-cols-2">
        {field(
          t("cluster.oidc.issuer.url"),
          "issuerUrl",
          schemaField("issuerUrl")?.placeholder || "https://keycloak.example.com/realms/prod",
        )}
        {field(
          t("cluster.oidc.client.id"),
          "clientId",
          schemaField("clientId")?.placeholder || "harbormaster",
        )}
        {field(t("cluster.oidc.username.claim"), "usernameClaim", "preferred_username")}
        {field(t("cluster.oidc.groups.claim"), "groupsClaim", "groups")}
      </div>
      {selected ? (
        <AppFieldsForm
          fields={(selected.fields ?? []).filter((f) => !CORE_KEYS.has(f.key))}
          values={value.providerFields ?? {}}
          disabled={disabled || !value.enabled}
          onChange={setProviderField}
        />
      ) : null}
    </div>
  );
}
