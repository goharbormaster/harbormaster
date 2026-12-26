import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useT } from "@/i18n";
import type { ClusterWebhookSpec } from "@/lib/deploy";

/**
 * Apiserver webhook token-auth settings block shared by the
 * create-cluster form and the per-cluster Cluster Settings tab.
 * The per-cluster shared secret is server-managed (auto-generated
 * at deploy, never round-tripped through the UI).
 */
export function ClusterWebhookFields({
  value,
  onChange,
  disabled,
}: {
  value: ClusterWebhookSpec;
  onChange: (patch: Partial<ClusterWebhookSpec>) => void;
  disabled?: boolean;
}) {
  const { t } = useT();
  const fieldsDisabled = disabled || !value.enabled;

  return (
    <div className="grid gap-3">
      <h4 className="text-sm font-semibold">{t("cluster.webhook.section")}</h4>
      <p className="text-xs text-muted-foreground">{t("cluster.webhook.section.hint")}</p>
      <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
        <Checkbox
          checked={value.enabled}
          disabled={disabled}
          aria-label={t("cluster.webhook.enable")}
          onCheckedChange={(checked) => onChange({ enabled: checked === true })}
        />
        {t("cluster.webhook.enable")}
      </label>
      <div className="grid gap-1.5">
        <Label>{t("cluster.webhook.url")}</Label>
        <Input
          value={value.url}
          placeholder="https://harbormaster.example.com/api/webhook/tokenreview"
          disabled={fieldsDisabled}
          aria-label={t("cluster.webhook.url")}
          onChange={(e) => onChange({ url: e.target.value })}
        />
      </div>
      <div className="grid gap-1.5">
        <Label>{t("cluster.webhook.ca")}</Label>
        <Textarea
          rows={3}
          spellCheck={false}
          value={value.caCertData}
          disabled={fieldsDisabled}
          placeholder="-----BEGIN CERTIFICATE-----"
          aria-label={t("cluster.webhook.ca")}
          onChange={(e) => onChange({ caCertData: e.target.value })}
        />
      </div>
      <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
        <Checkbox
          checked={value.insecureSkipTlsVerify}
          disabled={fieldsDisabled}
          aria-label={t("cluster.webhook.insecure")}
          onCheckedChange={(checked) =>
            onChange({ insecureSkipTlsVerify: checked === true })
          }
        />
        {t("cluster.webhook.insecure")}
      </label>
    </div>
  );
}
