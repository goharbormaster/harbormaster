import { Plus, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useT } from "@/i18n";
import type { NetworkSpec, SchemaField as SchemaFieldDef } from "@/lib/deploy";
import { SchemaField } from "@/features/clusters/SchemaField";

function defaultParams(schema: SchemaFieldDef[]): Record<string, string> {
  const params: Record<string, string> = {};
  for (const f of schema) {
    if (f.default !== undefined && f.default !== "") {
      params[f.key] = String(f.default);
    }
  }
  return params;
}

/**
 * Per-node network interfaces editor (shared by the create-cluster
 * pool form and the Add Node modal): a list of interfaces, each
 * with a desired IP and drydock per-node schema fields
 * (target="network") delivered in NetworkConfig.
 */
export function NetworkInterfacesField({
  value,
  onChange,
  schema,
  disabled,
}: {
  value: NetworkSpec[];
  onChange: (v: NetworkSpec[]) => void;
  /** Per-node schema fields targeting networks. */
  schema: SchemaFieldDef[];
  disabled?: boolean;
}) {
  const { t } = useT();

  const setOne = (i: number, next: NetworkSpec) =>
    onChange(value.map((n, idx) => (idx === i ? next : n)));
  const removeOne = (i: number) => onChange(value.filter((_, idx) => idx !== i));
  const addOne = () =>
    onChange([...value, { ip: "", params: defaultParams(schema) }]);

  return (
    <div className="grid gap-2">
      <div className="flex items-center justify-between gap-2">
        <Label>{t("pools.networks")}</Label>
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="gap-1"
          disabled={disabled}
          onClick={addOne}
        >
          <Plus className="h-3.5 w-3.5" />
          {t("nodes.add.network.interface")}
        </Button>
      </div>
      {value.map((net, i) => (
        <div key={i} className="grid gap-1.5 rounded-md border p-2">
          <div className="flex items-center justify-between">
            <Label>
              {t("nodes.network.interface")} {i + 1}
            </Label>
            <Button
              type="button"
              variant="ghost"
              size="icon"
              className="h-6 w-6"
              title={t("nodes.remove.network")}
              aria-label={t("nodes.remove.network")}
              disabled={disabled}
              onClick={() => removeOne(i)}
            >
              <X className="h-3.5 w-3.5" />
            </Button>
          </div>
          <div className="grid gap-1.5">
            <Label>{t("nodes.network.ip")}</Label>
            <Input
              value={net.ip}
              placeholder="192.0.2.160"
              disabled={disabled}
              aria-label={t("nodes.network.ip")}
              onChange={(e) => setOne(i, { ...net, ip: e.target.value })}
            />
          </div>
          {schema.map((f) => (
            <SchemaField
              key={f.key}
              field={f}
              kind="pernode"
              disabled={disabled}
              value={net.params?.[f.key] ?? String(f.default ?? "")}
              onChange={(v) =>
                setOne(i, {
                  ...net,
                  params: { ...(net.params ?? {}), [f.key]: v },
                })
              }
            />
          ))}
        </div>
      ))}
    </div>
  );
}
