import type { RefObject } from "react";
import { Eye, EyeOff, FolderOpen } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { QuartermasterSelect } from "@/components/QuartermasterSelect";
import {
  ClusterCniField,
  ClusterCriField,
  ClusterCsiField,
  ClusterGpuField,
} from "@/features/clusters/ClusterRuntimeFields";
import { useT } from "@/i18n";
import type { CatalogApp } from "@/lib/apps";
import type { CreateClusterForm } from "@/lib/deploy";

/**
 * Network & SSH block of the create form: control VIP, pod CIDR, CNI/CRI/CSI/GPU
 * selection (with the custom-CNI manifest), SSH user/password and private key
 * (manual or Quartermaster references).
 */
export function ClusterNetworkSection({
  form,
  set,
  update,
  apps,
  onCniChange,
  showSshPassword,
  onShowSshPasswordChange,
  sshFileRef,
  onSshKeyFile,
}: {
  form: CreateClusterForm;
  set: <K extends keyof CreateClusterForm>(key: K, value: CreateClusterForm[K]) => void;
  update: (fn: (prev: CreateClusterForm) => CreateClusterForm) => void;
  apps?: CatalogApp[];
  onCniChange: (value: string) => void;
  showSshPassword: boolean;
  onShowSshPasswordChange: (show: boolean) => void;
  sshFileRef: RefObject<HTMLInputElement | null>;
  onSshKeyFile: (file: File | undefined) => void | Promise<void>;
}) {
  const { t } = useT();
  return (
    <section className="border-t pt-4">
      <h3 className="mb-2 text-xs font-semibold tracking-wide text-muted-foreground uppercase">
        {t("common.kubernetes.network.ssh")}
      </h3>
      <div className="mb-3 grid grid-cols-3 gap-2">
        <div className="grid gap-1.5">
          <Label>{t("common.control.vip")}</Label>
          <Input
            value={form.controlVIP}
            placeholder="192.0.2.250"
            aria-label={t("common.control.vip")}
            onChange={(e) => set("controlVIP", e.target.value)}
          />
        </div>
        <div className="grid gap-1.5">
          <Label>{t("common.pod.cidr")}</Label>
          <Input
            value={form.podCIDR}
            placeholder="10.244.0.0/16"
            aria-label={t("common.pod.cidr")}
            onChange={(e) => set("podCIDR", e.target.value)}
          />
        </div>
        <ClusterCniField apps={apps} value={form.cni} onChange={onCniChange} />
        <ClusterCriField
          apps={apps}
          value={form.cri}
          fields={form.criFields}
          onChange={(cri, criFields) => update((prev) => ({ ...prev, cri, criFields }))}
          onFieldsChange={(criFields) => set("criFields", criFields)}
        />
        <ClusterCsiField
          apps={apps}
          value={form.csi}
          fields={form.csiFields}
          values={form.csiValues}
          onChange={(csi, csiFields) => update((prev) => ({ ...prev, csi, csiFields }))}
          onFieldsChange={(csiFields) => set("csiFields", csiFields)}
          onValuesChange={(csiValues) => set("csiValues", csiValues)}
        />
        <ClusterGpuField
          apps={apps}
          value={form.gpu}
          fields={form.gpuFields}
          values={form.gpuValues}
          onChange={(gpu, gpuFields) => update((prev) => ({ ...prev, gpu, gpuFields }))}
          onFieldsChange={(gpuFields) => set("gpuFields", gpuFields)}
          onValuesChange={(gpuValues) => set("gpuValues", gpuValues)}
        />
      </div>
      {form.cni === "custom" ? (
        <div className="mb-3 grid gap-1.5">
          <Label>{t("common.custom.cni.manifest.url.or.inline")}</Label>
          <Textarea
            rows={3}
            spellCheck={false}
            placeholder="https://example.com or paste YAML…"
            value={form.cniManifest}
            aria-label={t("common.custom.cni.manifest.url.or.inline")}
            onChange={(e) => set("cniManifest", e.target.value)}
          />
        </div>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-2">
        <div className="grid gap-2">
          <div className="grid gap-1.5">
            <Label>{t("common.ssh.user")}</Label>
            <Input
              value={form.sshUser}
              placeholder="user"
              autoComplete="off"
              aria-label={t("common.ssh.user")}
              onChange={(e) => set("sshUser", e.target.value)}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("common.ssh.password")}</Label>
            <div className="flex gap-1">
              <Input
                type={showSshPassword ? "text" : "password"}
                placeholder="••••••••"
                autoComplete="new-password"
                value={form.sshPassword}
                aria-label={t("common.ssh.password")}
                disabled={!!form.sshPasswordQuartermasterId}
                onChange={(e) => set("sshPassword", e.target.value)}
              />
              <Button
                type="button"
                variant="outline"
                size="icon"
                aria-label={t("ui.show.password")}
                title={t("ui.show.password")}
                onClick={() => onShowSshPasswordChange(!showSshPassword)}
              >
                {showSshPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
              </Button>
            </div>
            <QuartermasterSelect
              kind="ssh-password"
              value={form.sshPasswordQuartermasterId}
              ariaLabel={t("common.ssh.password")}
              onChange={(v) => set("sshPasswordQuartermasterId", v)}
            />
          </div>
        </div>
        <div className="grid gap-1.5">
          <div className="flex items-center justify-between gap-2">
            <Label>{t("common.ssh.private.key")}</Label>
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="gap-1"
              onClick={() => sshFileRef.current?.click()}
            >
              <FolderOpen className="h-3.5 w-3.5" />
              {t("common.load.key.file")}
            </Button>
            <input
              ref={sshFileRef}
              type="file"
              className="hidden"
              aria-hidden="true"
              tabIndex={-1}
              onChange={(e) => {
                void onSshKeyFile(e.target.files?.[0]);
                e.target.value = "";
              }}
            />
          </div>
          <QuartermasterSelect
            kind="ssh-private-key"
            value={form.sshKeyQuartermasterId}
            ariaLabel={t("common.ssh.private.key")}
            onChange={(v) => set("sshKeyQuartermasterId", v)}
          />
          <Textarea
            rows={4}
            spellCheck={false}
            disabled={!!form.sshKeyQuartermasterId}
            placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
            value={form.sshKey}
            aria-label={t("common.ssh.private.key")}
            onChange={(e) => set("sshKey", e.target.value)}
          />
        </div>
      </div>
    </section>
  );
}
