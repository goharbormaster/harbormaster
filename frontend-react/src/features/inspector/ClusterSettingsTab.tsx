import { useEffect, useRef, useState } from "react";
import { Eye, EyeOff, FolderOpen } from "lucide-react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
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
import { Textarea } from "@/components/ui/textarea";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import type { ClusterRecord } from "@/lib/cluster";
import { ConfirmDialog, type ConfirmOptions } from "@/features/clusters/ConfirmDialog";
import { NodeAutoscalerFields } from "@/features/clusters/NodeAutoscalerFields";
import {
  DEFAULT_CLUSTER_OIDC,
  DEFAULT_CLUSTER_WEBHOOK,
  DEFAULT_NODE_AUTOSCALER,
  type ClusterOIDCSpec,
  type ClusterWebhookSpec,
  type NodeAutoscalerSpec,
} from "@/lib/deploy";
import type { CatalogApp } from "@/lib/apps";
import type { DrydockInfo } from "@/lib/deploy";
import { SchemaField } from "@/features/clusters/SchemaField";
import { ClusterOidcFields } from "@/features/clusters/ClusterOidcFields";
import { ClusterCniField, ClusterCriField, ClusterCsiField } from "@/features/clusters/ClusterRuntimeFields";
import { ClusterWebhookFields } from "@/features/clusters/ClusterWebhookFields";
import { usePermission, PERMS } from "@/lib/perms";

import { QuartermasterSelect } from "@/features/quartermaster/QuartermasterSelect";
const K8S_VERSIONS = ["v1.37", "v1.36", "v1.35", "v1.34", "v1.33", "v1.32", "v1.31"];

interface SettingsForm {
  k8sVersion: string;
  cni: string;
  cniManifest: string;
  cri: string;
  criFields: Record<string, string>;
  csi: string;
  csiFields: Record<string, string>;
  csiValues: string;
  controlVIP: string;
  podCIDR: string;
  netInterface: string;
  sshUser: string;
  sshPassword: string;
  sshKey: string;
  sshPasswordQuartermasterId: string;
  sshKeyQuartermasterId: string;
  insecureHostKey: boolean;
  nodeAutoscaler: NodeAutoscalerSpec;
  oidc: ClusterOIDCSpec;
  webhookAuth: ClusterWebhookSpec;
  template: string;
  templateMixed: boolean;
  pluginConn: { conn: Record<string, string>; additional: Record<string, string> };
  applyNow: boolean;
}

/**
 * Cluster Settings tab (legacy cluster/settings.js parity): network
 * + SSH credentials form persisted via PUT /settings, with optional
 * immediate re-bootstrap (applyNow, confirmed). Password/key fields
 * left blank keep the current server-side values.
 */
export function ClusterSettingsTab({
  refLabel,
  cluster,
  onApplied,
}: {
  refLabel: string;
  cluster?: ClusterRecord;
  onApplied?: () => void;
}) {
  const { t } = useT();
  const [form, setForm] = useState<SettingsForm>({
    k8sVersion: "v1.35",
    cni: "flannel",
    cniManifest: "",
    cri: "containerd",
    criFields: {},
    csi: "",
    csiFields: {},
    csiValues: "",
    controlVIP: "",
    podCIDR: "",
    netInterface: "ens33",
    sshUser: "",
    sshPassword: "",
    sshKey: "",
    sshPasswordQuartermasterId: "",
    sshKeyQuartermasterId: "",
    insecureHostKey: false,
    nodeAutoscaler: { ...DEFAULT_NODE_AUTOSCALER },
    oidc: { ...DEFAULT_CLUSTER_OIDC },
    webhookAuth: { ...DEFAULT_CLUSTER_WEBHOOK },
    template: "",
    templateMixed: false,
    pluginConn: { conn: {}, additional: {} },
    applyNow: false,
  });
  const [showPassword, setShowPassword] = useState(false);
  const canSettings = usePermission(PERMS.clustersSettings);
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);
  const seededRef = useRef<string | null>(null);
  const sshFileRef = useRef<HTMLInputElement>(null);

  const appsQuery = useQuery<CatalogApp[]>({
    queryKey: ["apps"],
    queryFn: () => api.get<CatalogApp[]>("/api/apps"),
  });
  // The cluster's drydock schema (dynamic connection/additional
  // fields in the Drydock settings section below).
  const drydocksQuery = useQuery<DrydockInfo[]>({
    queryKey: ["drydocks"],
    queryFn: () => api.get<DrydockInfo[]>("/api/drydocks"),
  });
  const drydockInfo = (drydocksQuery.data ?? []).find((d) => d.name === cluster?.platform);

  const setPluginConnValue = (
    ns: "conn" | "additional",
    key: string,
    value: string,
  ) =>
    setForm((prev) => ({
      ...prev,
      pluginConn: { ...prev.pluginConn, [ns]: { ...prev.pluginConn[ns], [key]: value } },
    }));
  // Seed from the stored provision config once per cluster (legacy
  // populateSettingsForm on first detail refresh).
  useEffect(() => {
    const id = cluster?.id || refLabel;
    if (!cluster || seededRef.current === id) return;
    seededRef.current = id;
    const prov: any = cluster.config?.provision || (cluster.config as any)?.Provision || {};
    const na: any =
      (cluster.config as any)?.nodeAutoscaler ||
      (cluster.config as any)?.NodeAutoscaler ||
      {};
    const oc: any =
      (cluster.config as any)?.oidc || (cluster.config as any)?.OIDC || {};
    const wh: any =
      (cluster.config as any)?.webhookAuth ||
      (cluster.config as any)?.WebhookAuth ||
      {};
    const naNum = (lo: number | undefined, hi: number | undefined, dflt: number) =>
      lo ?? hi ?? dflt;
    setForm((prev) => ({
      ...prev,
      k8sVersion: prov.KubernetesVersion || "v1.35",
      cni: prov.CNI || "flannel",
      cniManifest: prov.CNIManifest || "",
      cri: prov.CRI || prov.cri || "containerd",
      criFields: { ...(prov.criFields ?? prov.CRIFields ?? {}) },
      csi: prov.CSI || prov.csi || "",
      csiFields: { ...(prov.csiFields ?? prov.CSIFields ?? {}) },
      csiValues: prov.CSIValues || prov.csiValues || "",
      controlVIP: prov.ControlVIP || "",
      podCIDR: prov.PodCIDR || "",
      netInterface: prov.NetInterface || "ens33",
      sshUser: prov.SSHConfig?.SSHUser || "",
      sshPassword: "",
      sshKey: "",
      sshPasswordQuartermasterId: prov.SSHConfig?.SSHPasswordQuartermasterID || "",
      sshKeyQuartermasterId: prov.SSHConfig?.SSHKeyQuartermasterID || "",
      insecureHostKey: prov.SSHConfig?.InsecureHostKey ?? false,
      nodeAutoscaler: {
        enabled: na.enabled ?? na.Enabled ?? DEFAULT_NODE_AUTOSCALER.enabled,
        minWorkers: naNum(na.minWorkers, na.MinWorkers, DEFAULT_NODE_AUTOSCALER.minWorkers),
        maxWorkers: naNum(na.maxWorkers, na.MaxWorkers, DEFAULT_NODE_AUTOSCALER.maxWorkers),
        scaleDownEnabled: na.scaleDownEnabled ?? na.ScaleDownEnabled ?? DEFAULT_NODE_AUTOSCALER.scaleDownEnabled,
        pendingThresholdMinutes: naNum(na.pendingThresholdMinutes, na.PendingThresholdMinutes, DEFAULT_NODE_AUTOSCALER.pendingThresholdMinutes),
        cooldownMinutes: naNum(na.cooldownMinutes, na.CooldownMinutes, DEFAULT_NODE_AUTOSCALER.cooldownMinutes),
        scaleUpUtilizationPercent: naNum(na.scaleUpUtilizationPercent, na.ScaleUpUtilizationPercent, DEFAULT_NODE_AUTOSCALER.scaleUpUtilizationPercent),
        scaleDownUtilizationPercent: naNum(na.scaleDownUtilizationPercent, na.ScaleDownUtilizationPercent, DEFAULT_NODE_AUTOSCALER.scaleDownUtilizationPercent),
      },
      oidc: {
        enabled: oc.enabled ?? oc.Enabled ?? DEFAULT_CLUSTER_OIDC.enabled,
        issuerUrl: oc.issuerUrl ?? oc.IssuerURL ?? DEFAULT_CLUSTER_OIDC.issuerUrl,
        clientId: oc.clientId ?? oc.ClientID ?? DEFAULT_CLUSTER_OIDC.clientId,
        usernameClaim: oc.usernameClaim ?? oc.UsernameClaim ?? DEFAULT_CLUSTER_OIDC.usernameClaim,
        groupsClaim: oc.groupsClaim ?? oc.GroupsClaim ?? DEFAULT_CLUSTER_OIDC.groupsClaim,
        providerAppId: oc.providerAppId ?? oc.ProviderAppID ?? DEFAULT_CLUSTER_OIDC.providerAppId,
        providerFields: { ...(oc.providerFields ?? oc.ProviderFields ?? {}) },
      },
      webhookAuth: {
        enabled: wh.enabled ?? wh.Enabled ?? DEFAULT_CLUSTER_WEBHOOK.enabled,
        url: wh.url ?? wh.URL ?? DEFAULT_CLUSTER_WEBHOOK.url,
        caCertData: wh.caCertData ?? wh.CACertData ?? DEFAULT_CLUSTER_WEBHOOK.caCertData,
        insecureSkipTlsVerify:
          wh.insecureSkipTlsVerify ?? wh.InsecureSkipTLSVerify ?? DEFAULT_CLUSTER_WEBHOOK.insecureSkipTlsVerify,
      },
      template: (() => {
        const poolTmpl = (p: any) => p?.vmConfig?.template ?? p?.VMConfig?.Template ?? "";
        const cfgAny: any = cluster.config as any;
        return (
          poolTmpl(cfgAny?.controlPlane ?? cfgAny?.ControlPlane) ||
          poolTmpl(cfgAny?.worker ?? cfgAny?.Worker) ||
          poolTmpl(cfgAny?.lb ?? cfgAny?.LB) ||
          ""
        );
      })(),
      templateMixed: (() => {
        const poolTmpl = (p: any) => p?.vmConfig?.template ?? p?.VMConfig?.Template ?? "";
        const cfgAny: any = cluster.config as any;
        const vals = [
          poolTmpl(cfgAny?.controlPlane ?? cfgAny?.ControlPlane),
          poolTmpl(cfgAny?.worker ?? cfgAny?.Worker),
          poolTmpl(cfgAny?.lb ?? cfgAny?.LB),
        ].filter(Boolean);
        return new Set(vals).size > 1;
      })(),
      pluginConn: {
        conn: { ...(((cluster.pluginConn as any)?.conn ?? (cluster.pluginConn as any)?.Conn ?? {}) as Record<string, string>) },
        additional: { ...(((cluster.pluginConn as any)?.additional ?? (cluster.pluginConn as any)?.Additional ?? {}) as Record<string, string>) },
      },
    }));
  }, [cluster, refLabel]);

  const set = <K extends keyof SettingsForm>(key: K, value: SettingsForm[K]) =>
    setForm((prev) => ({ ...prev, [key]: value }));

  const saveMutation = useMutation({
    mutationFn: async () =>
      api.put(`/api/clusters/${encodeURIComponent(refLabel)}/settings`, {
        kubernetesVersion: form.k8sVersion,
        cni: form.cni,
        cniManifest: form.cniManifest.trim(),
        cri: form.cri,
        criFields: { ...form.criFields },
        csi: form.csi,
        csiFields: { ...form.csiFields },
        csiValues: form.csiValues,
        controlVIP: form.controlVIP.trim(),
        podCIDR: form.podCIDR.trim(),
        netInterface: form.netInterface.trim(),
        sshUser: form.sshUser.trim(),
        sshPassword: form.sshPasswordQuartermasterId ? "" : form.sshPassword,
        sshKey: form.sshKeyQuartermasterId ? "" : form.sshKey.trim(),
        sshPasswordQuartermasterId: form.sshPasswordQuartermasterId,
        sshKeyQuartermasterId: form.sshKeyQuartermasterId,
        insecureHostKey: form.insecureHostKey,
        nodeAutoscaler: form.nodeAutoscaler,
        oidc: form.oidc,
        webhookAuth: form.webhookAuth,
        template: form.template,
        pluginConn: {
          conn: form.pluginConn.conn,
          additional: form.pluginConn.additional,
        },
        applyNow: form.applyNow,
      }),
    onSuccess: () => {
      if (form.applyNow) {
        toast.info(t("cluster.applying.new.settings.to.name", { name: refLabel }));
      } else {
        toast.success(t("cluster.cluster.settings.saved"));
      }
      onApplied?.();
    },
    onError: (err) => {
      console.error("Failed to apply cluster settings:", err);
    },
  });

  const [blueprintForm, setBlueprintForm] = useState<{ name: string; description: string } | null>(null);
  const canWriteBlueprints = usePermission(PERMS.blueprintsWrite);
  const saveBlueprintMutation = useMutation({
    mutationFn: async (bp: { name: string; description: string }) =>
      api.post("/api/blueprints", {
        name: bp.name.trim(),
        description: bp.description.trim(),
        platform: cluster?.platform ?? "",
        pluginConn: cluster?.pluginConn ?? {},
        cluster: cluster?.config ?? {},
        apps: [],
      }),
    onSuccess: () => {
      toast.success(t("blueprints.saved"));
      setBlueprintForm(null);
    },
    onError: (err) => toast.error(String(err)),
  });

  const onApply = () => {
    const na = form.nodeAutoscaler;
    if (na.maxWorkers > 0 && na.minWorkers > na.maxWorkers) {
      toast.error(t("autoscaler.invalid.bounds"));
      return;
    }
    if (form.applyNow) {
      setConfirm({
        title: "Apply New Cluster Settings",
        message: `Save settings (K8s ${form.k8sVersion}, CNI: ${form.cni}, CRI: ${form.cri}, CSI: ${form.csi || "none"}) and re-bootstrap cluster "${refLabel}" now? Existing workloads will be reset.`,
        confirmText: "Apply & Re-deploy",
        variant: "warn",
        onConfirm: async () => {
          setConfirm(null);
          await saveMutation.mutateAsync();
        },
      });
      return;
    }
    saveMutation.mutate();
  };

  const onSshKeyFile = async (file: File | undefined) => {
    if (!file) return;
    set("sshKey", await file.text());
    toast.success(t("cluster.loaded.ssh.key.name", { name: file.name }));
  };

  return (
    <div className="flex flex-col gap-4">
      <fieldset disabled={!canSettings} className="contents">
      <section className="rounded-lg border p-4">
        <h3 className="mb-1 text-sm font-semibold">{t("cluster.drydock.settings")}</h3>
        <p className="mb-3 text-xs text-muted-foreground">{t("cluster.drydock.hint")}</p>
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="grid gap-1.5">
            <Label>{t("cluster.drydock.template")}</Label>
            <Input
              value={form.template}
              disabled={!canSettings}
              placeholder="ubuntu-template / vm id / image alias"
              onChange={(e) => set("template", e.target.value)}
            />
            <p className="text-xs text-muted-foreground">
              {form.templateMixed
                ? t("cluster.drydock.templateMixed")
                : t("cluster.drydock.templateHint")}
            </p>
          </div>
        </div>
        {drydockInfo ? (
          <>
            {(drydockInfo.connSchema ?? []).length > 0 ? (
              <>
                <h4 className="mt-4 mb-2 text-sm font-semibold">
                  {t("drydocks.fields.connection")}
                </h4>
                <div className="grid gap-3 sm:grid-cols-2">
                  {(drydockInfo.connSchema ?? []).map((f) => (
                    <SchemaField
                      key={f.key}
                      field={f}
                      kind="conn"
                      value={form.pluginConn.conn[f.key] ?? ""}
                      disabled={!canSettings}
                      onChange={(v) => setPluginConnValue("conn", f.key, v)}
                    />
                  ))}
                </div>
              </>
            ) : null}
            {(drydockInfo.additionalSchema ?? []).length > 0 ? (
              <>
                <h4 className="mt-4 mb-2 text-sm font-semibold">
                  {t("drydocks.fields.additional")}
                </h4>
                <div className="grid gap-3 sm:grid-cols-2">
                  {(drydockInfo.additionalSchema ?? []).map((f) => (
                    <SchemaField
                      key={f.key}
                      field={f}
                      kind="additional"
                      value={form.pluginConn.additional[f.key] ?? ""}
                      disabled={!canSettings}
                      onChange={(v) => setPluginConnValue("additional", f.key, v)}
                    />
                  ))}
                </div>
              </>
            ) : null}
          </>
        ) : (
          <p className="mt-3 text-xs text-muted-foreground">
            {t("cluster.drydock.missing", { platform: cluster?.platform || "" })}
          </p>
        )}
      </section>

      <section className="rounded-lg border p-4">
        <h3 className="mb-3.5 text-sm font-semibold">
          {t("common.cluster.network.configuration")}
        </h3>
        <div className="mb-1 grid gap-3 sm:grid-cols-2">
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
                    {v === "v1.37" ? " (Latest)" : ""}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <ClusterCniField
            apps={appsQuery.data}
            value={form.cni}
            onChange={(v) => set("cni", v)}
          />
          <ClusterCriField
            apps={appsQuery.data}
            value={form.cri}
            fields={form.criFields}
            onChange={(cri, criFields) => setForm((prev) => ({ ...prev, cri, criFields }))}
            onFieldsChange={(criFields) => set("criFields", criFields)}
          />
          <ClusterCsiField
            apps={appsQuery.data}
            value={form.csi}
            fields={form.csiFields}
            values={form.csiValues}
            onChange={(csi, csiFields) => setForm((prev) => ({ ...prev, csi, csiFields }))}
            onFieldsChange={(csiFields) => set("csiFields", csiFields)}
            onValuesChange={(csiValues) => set("csiValues", csiValues)}
          />
        </div>
        {form.cni === "custom" ? (
          <div className="mb-3 grid gap-1.5">
            <Label>{t("common.custom.cni.manifest.url.or.inline")}</Label>
            <Textarea
              rows={4}
              spellCheck={false}
              placeholder="https://example.com or paste YAML..."
              value={form.cniManifest}
              aria-label={t("common.custom.cni.manifest.url.or.inline")}
              onChange={(e) => set("cniManifest", e.target.value)}
            />
          </div>
        ) : null}
        <div className="grid gap-3 sm:grid-cols-3">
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
          <div className="grid gap-1.5">
            <Label>{t("settings.network.interface")}</Label>
            <Input
              value={form.netInterface}
              placeholder="ens33"
              aria-label={t("settings.network.interface")}
              onChange={(e) => set("netInterface", e.target.value)}
            />
          </div>
        </div>
      </section>

      <section className="rounded-lg border p-4">
        <h3 className="mb-3.5 text-sm font-semibold">
          {t("settings.ssh.node.credentials")}
        </h3>
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="grid content-between gap-3">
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
              <Label>{t("settings.ssh.password.leave.blank.to.keep")}</Label>
              <div className="flex gap-1">
                <Input
                  type={showPassword ? "text" : "password"}
                  placeholder="••••••••"
                  autoComplete="new-password"
                  value={form.sshPassword}
                  aria-label={t("settings.ssh.password.leave.blank.to.keep")}
                  disabled={!!form.sshPasswordQuartermasterId}
                  onChange={(e) => set("sshPassword", e.target.value)}
                />
                <Button
                  type="button"
                  variant="outline"
                  size="icon"
                  aria-label={t("ui.show.password")}
                  title={t("ui.show.password")}
                  onClick={() => setShowPassword((s) => !s)}
                >
                  {showPassword ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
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
              <Label>{t("settings.ssh.private.key.leave.blank.to")}</Label>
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
              aria-label={t("settings.ssh.private.key.leave.blank.to")}
              onChange={(e) => set("sshKey", e.target.value)}
            />
          </div>
          <div className="grid gap-1.5">
            <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
              <Checkbox
                checked={form.insecureHostKey}
                aria-label={t("settings.skip.ssh.host.key.verification")}
                onCheckedChange={(v) => set("insecureHostKey", v === true)}
              />
              {t("settings.skip.ssh.host.key.verification")}
            </label>
            <p className="text-xs text-muted-foreground">
              {t("settings.lab.only.prefer.a.populated.known")}
            </p>
          </div>
        </div>
      </section>

      <section className="rounded-lg border p-4">
        <ClusterOidcFields
          value={form.oidc}
          providers={appsQuery.data}
          onChange={(patch) => set("oidc", { ...form.oidc, ...patch })}
        />
        <p className="mt-3 text-xs text-muted-foreground">
          {t("cluster.oidc.apply.note")}
        </p>
      </section>

      <section className="rounded-lg border p-4">
        <ClusterWebhookFields
          value={form.webhookAuth}
          onChange={(patch) =>
            set("webhookAuth", { ...form.webhookAuth, ...patch })
          }
        />
        <p className="mt-3 text-xs text-muted-foreground">
          {t("cluster.webhook.apply.note")}
        </p>
      </section>

      <section className="rounded-lg border p-4">
        <NodeAutoscalerFields
          value={form.nodeAutoscaler}
          onChange={(patch) =>
            set("nodeAutoscaler", { ...form.nodeAutoscaler, ...patch })
          }
        />
        <p className="mt-3 text-xs text-muted-foreground">
          {t("autoscaler.global.hint")}
        </p>
      </section>

      <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border bg-[var(--surface-dark)] px-4 py-3.5">
        <label className="inline-flex cursor-pointer items-center gap-2.5 text-sm">
          <Checkbox
            checked={form.applyNow}
            aria-label={t("common.reset.re.apply.configuration.to.cluster")}
            onCheckedChange={(v) => set("applyNow", v === true)}
          />
          {t("common.reset.re.apply.configuration.to.cluster")}
        </label>
        <Button disabled={saveMutation.isPending} onClick={onApply}>
          {saveMutation.isPending
            ? form.applyNow
              ? t("cluster.applying")
              : t("cluster.saving")
            : t("settings.apply.new.settings")}
        </Button>
      </div>

      </fieldset>

      {canWriteBlueprints ? (
        <div className="rounded-lg border px-4 py-3.5">
          {blueprintForm ? (
            <div className="grid gap-3">
              <div className="grid gap-1.5">
                <Label>{t("blueprints.name")}</Label>
                <Input
                  value={blueprintForm.name}
                  aria-label={t("blueprints.name")}
                  onChange={(e) => setBlueprintForm({ ...blueprintForm, name: e.target.value })}
                />
              </div>
              <div className="grid gap-1.5">
                <Label>{t("blueprints.description")}</Label>
                <Input
                  value={blueprintForm.description}
                  aria-label={t("blueprints.description")}
                  onChange={(e) => setBlueprintForm({ ...blueprintForm, description: e.target.value })}
                />
              </div>
              <div className="flex flex-wrap gap-2">
                <Button
                  size="sm"
                  disabled={!blueprintForm.name.trim() || saveBlueprintMutation.isPending}
                  onClick={() => saveBlueprintMutation.mutate(blueprintForm)}
                >
                  {t("blueprints.save")}
                </Button>
                <Button size="sm" variant="outline" onClick={() => setBlueprintForm(null)}>
                  {t("settings.cancel")}
                </Button>
              </div>
            </div>
          ) : (
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-sm text-muted-foreground">{t("blueprints.save.as.hint")}</span>
              <Button
                size="sm"
                variant="outline"
                onClick={() =>
                  setBlueprintForm({ name: `${refLabel} blueprint`, description: "" })
                }
              >
                {t("blueprints.save.as")}
              </Button>
            </div>
          )}
        </div>
      ) : null}

      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </div>
  );
}
