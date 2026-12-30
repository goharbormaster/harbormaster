import { useEffect, useMemo, useRef, useState, memo } from "react";
import { X, Plus } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { useT } from "@/i18n";
import { NodePoolsSection } from "./NodePoolsSection";
import { ClusterIdentitySection } from "./ClusterIdentitySection";
import { ClusterConnSection } from "./ClusterConnSection";
import { ClusterNetworkSection } from "./ClusterNetworkSection";
import { useClusterForm } from "./useClusterForm";
import { api } from "@/lib/api";
import { errText } from "@/lib/errors";
import {
  buildCreateClusterPayload,
  emptyForm,
  formFromDefaults,
  sizingTotals,
  validateDisks,
  type DrydockInfo,
  type DefaultsResponse,
  type ExistingNodeSpec,
  type SchemaField as SchemaFieldDef,
} from "@/lib/deploy";
import type { CatalogApp } from "@/lib/apps";
import { seedAppSpecs } from "@/lib/apps";
import type { ClusterRecord } from "@/lib/cluster";
import { NodeAutoscalerFields } from "@/features/clusters/NodeAutoscalerFields";
import { ClusterOidcFields } from "@/features/clusters/ClusterOidcFields";
import { AppSetPicker } from "@/features/apps/AppSetPicker";
import type { ClusterBlueprint } from "@/lib/blueprints";
import { blueprintAsDefaults } from "@/lib/blueprints";
import { ClusterWebhookFields } from "@/features/clusters/ClusterWebhookFields";
import { cn } from "@/lib/utils";

// Odd counts only: etcd quorum is floor(n/2)+1, so an even count
// tolerates no more failures than the odd count below it (4 ≈ 3,
// 2 ≈ 1) while costing an extra member. 9 is the practical ceiling
// (7 already tolerates 3 simultaneous failures; beyond that, scale
// workers/etcd separately, don't grow the CP membership).
/**
 * Free-text domain combobox: suggestions from existing domains
 * (managed + derived) with custom values allowed. Selection via
 * onMouseDown so it commits before the input blur closes the list.
 */
/**
 * Create & Register cluster modal (legacy deploy_modal.js parity):
 * drydock platform + schema-driven conn/additional fields,
 * cluster identity (live duplicate-name check), network/SSH,
 * node pools with per-disk layouts and mount points, live sizing
 * summary. Submits POST /api/clusters with the legacy payload shape.
 */
function CreateClusterModalInner({
  open,
  onClose,
  onCreated,
  initialExistingMode,
  initialBlueprint,
}: {
  open: boolean;
  onClose: () => void;
  onCreated?: () => void;
  /** Preset from the pre-create path chooser (existing-VM deploy). */
  initialExistingMode?: boolean;
  /** Saved cluster spec to prefill the form with (review-first). */
  initialBlueprint?: ClusterBlueprint | null;
}) {
  const { t, lang } = useT();
  const queryClient = useQueryClient();
  const { form, set, update } = useClusterForm(emptyForm());
  const [submitting, setSubmitting] = useState(false);
  const [showSshPassword, setShowSshPassword] = useState(false);
  const sshFileRef = useRef<HTMLInputElement>(null);
  const [shownNodePasswords, setShownNodePasswords] = useState<Record<number, boolean>>({});
  const nodeKeyFileRef = useRef<HTMLInputElement>(null);
  const [nodeKeyTarget, setNodeKeyTarget] = useState<number | null>(null);
  const defaultsAppliedRef = useRef(false);

  const defaultsQuery = useQuery<DefaultsResponse>({
    queryKey: ["defaults"],
    queryFn: () => api.get<DefaultsResponse>("/api/defaults"),
    enabled: open,
  });
  const drydocksQuery = useQuery<DrydockInfo[]>({
    queryKey: ["drydocks"],
    queryFn: () => api.get<DrydockInfo[]>("/api/drydocks"),
    enabled: open,
  });
  const appsQuery = useQuery<CatalogApp[]>({
    queryKey: ["apps"],
    queryFn: () => api.get<CatalogApp[]>("/api/apps"),
    enabled: open,
  });
  const clustersQuery = useQuery<ClusterRecord[]>({
    queryKey: ["clusters"],
    queryFn: () => api.get<ClusterRecord[]>("/api/clusters"),
    enabled: open,
  });
  const domainsQuery = useQuery<{ domain: string }[]>({
    queryKey: ["domains"],
    queryFn: () => api.get<{ domain: string }[]>("/api/domains"),
    enabled: open,
  });
  const domainOptions = useMemo(
    () => (domainsQuery.data ?? []).map((d) => d.domain),
    [domainsQuery.data],
  );

  const drydocks = useMemo(() => drydocksQuery.data ?? [], [drydocksQuery.data]);
  const activeDrydock = drydocks.find((d) => d.name === form.platform);
  const connSchema = activeDrydock?.connSchema ?? [];
  const additionalSchema = activeDrydock?.additionalSchema ?? [];
  const perNodeSchema = activeDrydock?.perNodeSchema ?? [];
  const networkSchema = perNodeSchema.filter((f) => f.target === "network");
  const diskSchema = perNodeSchema.filter((f) => f.target === "disk");
  const gpuSchema = perNodeSchema.filter((f) => f.target === "gpu");

  // Preset the node source from the pre-create path chooser when the
  // dialog opens (the in-form toggle can still flip it afterwards).
  useEffect(() => {
    if (!open) return;
    update((prev) => {
      const want = !!initialExistingMode;
      if (prev.existingMode === want) return prev;
      return {
        ...prev,
        existingMode: want,
        existingNodes:
          want && prev.existingNodes.length === 0
            ? [
                { name: "", ip: "", role: "control-plane" },
                { name: "", ip: "", role: "worker" },
              ]
            : prev.existingNodes,
      };
    });
  }, [open, initialExistingMode, update]);

  // Apply server defaults once per dialog session (legacy applies at init),
  // then layer a blueprint prefill on top when one was handed over.
  useEffect(() => {
    if (open && defaultsQuery.data && !defaultsAppliedRef.current) {
      defaultsAppliedRef.current = true;
      update((prev) => ({
        ...prev,
        ...formFromDefaults(defaultsQuery.data),
        ...(initialBlueprint ? formFromDefaults(blueprintAsDefaults(initialBlueprint)) : {}),
        // The app set is per-create-session: a blueprint prefill fills it,
        // a plain "Create cluster" starts empty (never the last selection).
        installApps: initialBlueprint
          ? (initialBlueprint.apps ?? []).map((a) => ({
              appId: a.appId,
              fields: a.fields,
              valuesYaml: a.valuesYaml,
            }))
          : [],
      }));
    }
    if (!open) defaultsAppliedRef.current = false;
  }, [open, defaultsQuery.data, initialBlueprint, update]);

  // A blueprint's app entries can be bare IDs: seed their fields/values
  // from the catalog. Idempotent (only fills empty entries), so it also
  // re-runs when the async defaults populate the list after the catalog.
  useEffect(() => {
    if (!open) return;
    const catalog = appsQuery.data;
    if (!catalog) return;
    update((prev) => {
      const next = seedAppSpecs(prev.installApps, catalog);
      return next === prev.installApps ? prev : { ...prev, installApps: next };
    });
  }, [open, appsQuery.data, defaultsQuery.data, update]);

  // Default platform: the first installed drydock. A server
  // default naming an uninstalled drydock (or none installed at
  // all) must never surface as the selected platform.
  useEffect(() => {
    if (!open) return;
    if (drydocks.length === 0) {
      if (form.platform) update((prev) => ({ ...prev, platform: "" }));
      return;
    }
    if (!drydocks.some((d) => d.name === form.platform)) {
      update((prev) => ({ ...prev, platform: drydocks[0].name }));
    }
  }, [open, form.platform, drydocks, update]);

  // Seed conn/additional values from schema defaults (legacy:
  // initialValue = defaultValue ?? field.default) once per platform.
  const seededPlatformRef = useRef<string | null>(null);
  useEffect(() => {
    if (!open || !form.platform || seededPlatformRef.current === form.platform) return;
    const dep = drydocks.find((d) => d.name === form.platform);
    if (!dep) return;
    seededPlatformRef.current = form.platform;
    const pc = defaultsQuery.data?.pluginConn || {};
    const baseConn = pc.conn || pc.Conn || {};
    const baseAdditional = pc.additional || pc.Additional || {};
    const initValues = (
      schema: SchemaFieldDef[] | undefined,
      base: Record<string, string>,
    ): Record<string, string> => {
      const out: Record<string, string> = {};
      for (const f of schema ?? []) out[f.key] = String(base[f.key] ?? f.default ?? "");
      return out;
    };
    update((prev) => {
      if (prev.platform !== form.platform) return prev;
      const hasConn = Object.keys(prev.conn).length > 0;
      const hasAdditional = Object.keys(prev.additional).length > 0;
      return {
        ...prev,
        conn: hasConn ? prev.conn : initValues(dep.connSchema, baseConn),
        additional: hasAdditional ? prev.additional : initValues(dep.additionalSchema, baseAdditional),
      };
    });
  }, [open, form.platform, drydocks, defaultsQuery.data, update]);


  const setExistingMode = (on: boolean) =>
    update((prev) => ({
      ...prev,
      existingMode: on,
      existingNodes:
        on && prev.existingNodes.length === 0
          ? [
              { name: "", ip: "", role: "control-plane" },
              { name: "", ip: "", role: "worker" },
            ]
          : prev.existingNodes,
    }));
  const updateExistingNode = (index: number, patch: Partial<ExistingNodeSpec>) =>
    set(
      "existingNodes",
      form.existingNodes.map((r, i) => (i === index ? { ...r, ...patch } : r)),
    );
  const addExistingNode = () =>
    set("existingNodes", [...form.existingNodes, { name: "", ip: "", role: "worker" }]);
  const removeExistingNode = (index: number) =>
    set(
      "existingNodes",
      form.existingNodes.filter((_, i) => i !== index),
    );

  const setCni = (value: string) => {
    update((prev) => {
      let podCIDR = prev.podCIDR;
      if (value === "calico" && podCIDR === "10.244.0.0/16") podCIDR = "192.168.0.0/16";
      else if (value === "flannel" && podCIDR === "192.168.0.0/16") podCIDR = "10.244.0.0/16";
      return { ...prev, cni: value, podCIDR };
    });
  };

  // Toggle one catalog app in the post-deploy app set (blueprint apps
  // arrive preselected and can be removed or extended here).

  const setPlatform = (platform: string) => {
    // Legacy re-renders schema fields from base defaults on switch.
    const pc = defaultsQuery.data?.pluginConn || {};
    const baseConn = pc.conn || pc.Conn || {};
    const baseAdditional = pc.additional || pc.Additional || {};
    const dep = drydocks.find((d) => d.name === platform);
    const initValues = (
      schema: SchemaFieldDef[] | undefined,
      base: Record<string, string>,
    ): Record<string, string> => {
      const out: Record<string, string> = {};
      for (const f of schema ?? []) {
        out[f.key] = String(base[f.key] ?? f.default ?? "");
      }
      return out;
    };
    update((prev) => ({
      ...prev,
      platform,
      conn: initValues(dep?.connSchema, baseConn),
      additional: initValues(dep?.additionalSchema, baseAdditional),
    }));
  };

  const existingNames = useMemo(
    () => new Set((clustersQuery.data ?? []).map((c) => String(c.name || "").toLowerCase())),
    [clustersQuery.data],
  );
  const nameDuplicate =
    form.clusterName.trim() !== "" &&
    existingNames.has(form.clusterName.trim().toLowerCase());

  const totals = sizingTotals(form);

  const submitMutation = useMutation({
    mutationFn: async () => {
      const payload = buildCreateClusterPayload(defaultsQuery.data ?? {}, form);
      return api.post("/api/clusters", payload);
    },
    onSuccess: () => {
      toast.success(t("cluster.cluster.registered.name", { name: form.clusterName.trim() }));
      onClose();
      onCreated?.();
      void queryClient.invalidateQueries({ queryKey: ["clusters"] });
    },
    onError: (err) => toast.error(errText(err, t("common.failed"))),
    onSettled: () => setSubmitting(false),
  });

  const onSubmit = () => {
    const diskCheck = validateDisks(form);
    if (!diskCheck.ok) {
      toast.error(t(diskCheck.key, diskCheck.params));
      return;
    }
    for (const f of form.existingMode ? [] : connSchema) {
      if (f.required && !(form.conn[f.key] ?? "").trim()) {
        toast.error(`${f.labels?.[lang] || f.label || f.key} *`);
        return;
      }
    }
    for (const f of form.existingMode ? [] : additionalSchema) {
      if (f.required && !(form.additional[f.key] ?? "").trim()) {
        toast.error(`${f.labels?.[lang] || f.label || f.key} *`);
        return;
      }
    }
    if (!form.clusterName.trim()) {
      toast.warning(t("cluster.cluster.name.is.required"));
      return;
    }
    if (form.existingMode) {
      const rows = form.existingNodes ?? [];
      if (!rows.some((r) => r.role === "control-plane")) {
        toast.error(t("cluster.existing.nodes.need.cp"));
        return;
      }
      if (rows.some((r) => !r.ip.trim())) {
        toast.error(t("cluster.existing.nodes.ip.required"));
        return;
      }
      const ips = rows.map((r) => r.ip.trim());
      if (new Set(ips).size !== ips.length) {
        toast.error(t("cluster.existing.nodes.duplicate.ip"));
        return;
      }
    }
    const na = form.nodeAutoscaler;
    if (na.maxWorkers > 0 && na.minWorkers > na.maxWorkers) {
      toast.error(t("autoscaler.invalid.bounds"));
      return;
    }
    if (nameDuplicate) return;
    setSubmitting(true);
    submitMutation.mutate();
  };

  const onSshKeyFile = async (file: File | undefined) => {
    if (!file) return;
    const text = await file.text();
    set("sshKey", text);
    toast.success(t("cluster.loaded.ssh.key.name", { name: file.name }));
  };

  const onNodeSshKeyFile = async (file: File | undefined) => {
    if (!file || nodeKeyTarget === null) return;
    const text = await file.text();
    updateExistingNode(nodeKeyTarget, { sshKey: text });
    toast.success(t("cluster.loaded.ssh.key.name", { name: file.name }));
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-h-[92vh] overflow-y-auto sm:max-w-5xl">
        <DialogHeader>
          <DialogTitle>{t("common.create.register.new.cluster")}</DialogTitle>
        </DialogHeader>

        <div className="grid gap-5 md:grid-cols-2">
          {/* Left: drydock/connection, identity, network & SSH */}
          <div className={cn("flex flex-col gap-5", form.existingMode && "md:col-span-2")}>
            <section>
              <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
                <Checkbox
                  checked={form.existingMode}
                  aria-label={t("cluster.existing.vms.use")}
                  onCheckedChange={(checked) => setExistingMode(checked === true)}
                />
                {t("cluster.existing.vms.use")}
              </label>
              <p className="mt-1 text-xs text-muted-foreground">
                {t("cluster.existing.vms.hint")}
              </p>
            </section>
            <ClusterConnSection
              form={form}
              set={set}
              connSchema={connSchema}
              additionalSchema={additionalSchema}
              onUpdateExistingNode={updateExistingNode}
              onAddExistingNode={addExistingNode}
              onRemoveExistingNode={removeExistingNode}
              drydocks={drydocksQuery.data ?? []}
              onPlatformChange={setPlatform}
              shownNodePasswords={shownNodePasswords}
              onToggleNodePassword={(i, show) =>
                setShownNodePasswords((s) => ({ ...s, [i]: show }))
              }
              nodeKeyFileRef={nodeKeyFileRef}
              onNodeSshKeyTarget={setNodeKeyTarget}
              onNodeSshKeyFile={onNodeSshKeyFile}
            />

            <ClusterIdentitySection
              form={form}
              set={set}
              nameDuplicate={nameDuplicate}
              domainOptions={domainOptions}
            />

            <ClusterNetworkSection
              form={form}
              set={set}
              update={update}
              apps={appsQuery.data}
              onCniChange={setCni}
              showSshPassword={showSshPassword}
              onShowSshPasswordChange={setShowSshPassword}
              sshFileRef={sshFileRef}
              onSshKeyFile={onSshKeyFile}
            />

            <section className="border-t pt-4">
              <ClusterOidcFields
                value={form.oidc}
                providers={appsQuery.data}
                onChange={(patch) => set("oidc", { ...form.oidc, ...patch })}
              />
            </section>

            <section className="border-t pt-4">
              <ClusterWebhookFields
                value={form.webhookAuth}
                onChange={(patch) =>
                  set("webhookAuth", { ...form.webhookAuth, ...patch })
                }
              />
            </section>

            <section className="border-t pt-4">
              {!form.existingMode ? (
                <NodeAutoscalerFields
                  value={form.nodeAutoscaler}
                  onChange={(patch) =>
                    set("nodeAutoscaler", { ...form.nodeAutoscaler, ...patch })
                  }
                />
              ) : null}
            </section>

            <section className="border-t pt-4">
              <div className="mb-2 flex items-center justify-between gap-2">
                <h3 className="text-sm font-semibold">{t("cluster.install.apps.title")}</h3>
                <span className="rounded-full bg-muted px-2 py-0.5 text-xs">
                  {form.installApps.length}
                </span>
              </div>
              <p className="mb-2 text-xs text-muted-foreground">
                {t("cluster.install.apps.hint")}
              </p>
              <AppSetPicker
                apps={appsQuery.data}
                value={form.installApps}
                onChange={(v) => set("installApps", v)}
              />
            </section>
          </div>

          <NodePoolsSection
            form={form}
            set={set}
            networkSchema={networkSchema}
            diskSchema={diskSchema}
            gpuSchema={gpuSchema}
            totals={totals}
          />
        </div>

        <DialogFooter>
          <Button variant="outline" onClick={onClose}><X />
            {t("settings.cancel")}
          </Button>
          <Button disabled={submitting || nameDuplicate} onClick={onSubmit}><Plus />
            {submitting ? "Registering..." : t("common.register.cluster")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export const CreateClusterModal = memo(CreateClusterModalInner);
