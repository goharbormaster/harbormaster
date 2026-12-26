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
import { K8S_VERSIONS, LATEST_K8S_VERSION, type CreateClusterForm } from "@/lib/deploy";
import { cn } from "@/lib/utils";
import { DomainCombobox } from "./DomainCombobox";

/**
 * Cluster identity block of the create form: name (with the live
 * duplicate check), domain (editable combobox) and Kubernetes version,
 * plus the force-recreate toggle outside existing-VM mode.
 */
export function ClusterIdentitySection({
  form,
  set,
  nameDuplicate,
  domainOptions,
}: {
  form: CreateClusterForm;
  set: <K extends keyof CreateClusterForm>(key: K, value: CreateClusterForm[K]) => void;
  nameDuplicate: boolean;
  domainOptions: string[];
}) {
  const { t } = useT();
  return (
    <section className="border-t pt-4">
      <h3 className="mb-2 text-xs font-semibold tracking-wide text-muted-foreground uppercase">
        {t("common.cluster.identity")}
      </h3>
      <div className="grid grid-cols-3 gap-2">
        <div className="grid gap-1.5">
          <Label>{t("common.cluster.name")}</Label>
          <Input
            value={form.clusterName}
            placeholder="prod-cluster"
            aria-label={t("common.cluster.name")}
            aria-invalid={nameDuplicate || undefined}
            className={cn(nameDuplicate && "border-destructive")}
            onChange={(e) => set("clusterName", e.target.value)}
          />
          {/* Reserved hint line keeps the row parallel. */}
          <p
            role={nameDuplicate ? "alert" : undefined}
            className={cn("min-h-8 text-xs", nameDuplicate && "text-destructive")}
          >
            {nameDuplicate ? t("cluster.cluster.with.this.name.already.exists") : " "}
          </p>
        </div>
        <div className="grid gap-1.5">
          <Label>{t("common.cluster.domain")}</Label>
          <DomainCombobox
            value={form.clusterDomain}
            options={domainOptions}
            ariaLabel={t("common.cluster.domain")}
            onChange={(v) => set("clusterDomain", v)}
          />
          <p className="min-h-8 text-xs text-muted-foreground">{t("common.cluster.domain.hint")}</p>
        </div>
        <div className="grid gap-1.5">
          <Label>{t("common.kubernetes.version")}</Label>
          <Select
            value={form.k8sVersion}
            items={K8S_VERSIONS.map((v) => ({ value: v, label: v }))}
            onValueChange={(v) => v && set("k8sVersion", v)}
          >
            <SelectTrigger className="w-full" aria-label={t("common.kubernetes.version")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {K8S_VERSIONS.map((v) => (
                <SelectItem key={v} value={v}>
                  {v}
                  {v === LATEST_K8S_VERSION ? " (Latest)" : ""}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <p className="min-h-8 text-xs text-muted-foreground"> </p>
        </div>
      </div>
      {!form.existingMode ? (
        <label className="mt-2 inline-flex cursor-pointer items-center gap-2 text-sm">
          <Checkbox
            checked={form.forceRecreate}
            onCheckedChange={(checked) => set("forceRecreate", checked === true)}
            aria-label={t("common.force.recreate.existing.vms")}
          />
          {t("common.force.recreate.existing.vms")}
        </label>
      ) : null}
    </section>
  );
}
