import { Ban, Download, Eraser, Play, Power, Rocket, RotateCcw, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { cn } from "@/lib/utils";

export type LifecycleEndpoint = "deploy" | "clean" | "start" | "stop" | "reboot";

interface LifecycleSpec {
  endpoint: LifecycleEndpoint;
  titleKey: string;
  messageKey: string;
  confirmKey: string;
  toastKey: string;
  variant: "primary" | "warn";
  icon: typeof Rocket;
  labelKey: string;
}

export const LIFECYCLE: Record<LifecycleEndpoint, LifecycleSpec> = {
  deploy: {
    endpoint: "deploy",
    titleKey: "cluster.deploy.cluster",
    messageKey: "cluster.provision.vms.and.bootstrap.kubernetes.for.name",
    confirmKey: "cluster.start.deploy",
    toastKey: "cluster.deployment.started.for.name",
    variant: "primary",
    icon: Rocket,
    labelKey: "common.deploy",
  },
  clean: {
    endpoint: "clean",
    titleKey: "cluster.clean.kubernetes.cluster",
    messageKey: "cluster.reset.kubeadm.and.wipe.kubernetes.from.name",
    confirmKey: "cluster.clean.nodes",
    toastKey: "cluster.cleaning.kubernetes.on.name",
    variant: "warn",
    icon: Eraser,
    labelKey: "common.clean",
  },
  start: {
    endpoint: "start",
    titleKey: "cluster.start.cluster",
    messageKey: "cluster.power.on.all.stopped.vms.in.name",
    confirmKey: "cluster.start.cluster",
    toastKey: "cluster.starting.vms.for.name",
    variant: "primary",
    icon: Play,
    labelKey: "common.start",
  },
  stop: {
    endpoint: "stop",
    titleKey: "cluster.stop.cluster",
    messageKey: "cluster.power.off.all.vms.in.cluster.name",
    confirmKey: "cluster.stop.cluster",
    toastKey: "cluster.stopping.vms.for.name",
    variant: "warn",
    icon: Power,
    labelKey: "common.stop",
  },
  reboot: {
    endpoint: "reboot",
    titleKey: "cluster.reboot.cluster",
    messageKey: "cluster.reboot.all.vms.in.cluster.name",
    confirmKey: "cluster.reboot.cluster",
    toastKey: "cluster.rebooting.vms.for.name",
    variant: "warn",
    icon: RotateCcw,
    labelKey: "common.reboot",
  },
};

function LifecycleButton({
  spec,
  disabled,
  title,
  onClick,
}: {
  spec: LifecycleSpec;
  disabled?: boolean;
  title?: string;
  onClick: () => void;
}) {
  const { t } = useT();
  const Icon = spec.icon;
  return (
    <Button
      variant={spec.variant === "warn" ? "outline" : "default"}
      disabled={disabled}
      title={title}
      className={cn(
        "gap-1.5 capitalize",
        spec.variant === "warn" &&
          "border-[var(--warn)]/50 text-[var(--warn)] hover:bg-[var(--warn)]/10",
      )}
      onClick={onClick}
    >
      <Icon className="h-4 w-4" />
      {t(spec.labelKey)}
    </Button>
  );
}

export interface ClusterActionsProps {
  isExternal: boolean;
  isExisting: boolean;
  isReady: boolean;
  running: boolean;
  hasNodes: boolean;
  canDeploy: boolean;
  canPower: boolean;
  canDeleteCluster: boolean;
  canCancel: boolean;
  canKubeconfig: boolean;
  power?: { running?: number; stopped?: number };
  startDisabled: boolean;
  stopDisabled: boolean;
  rebootDisabled: boolean;
  webhookKubeconfigPending: boolean;
  clusterHasKubeconfig: boolean;
  webhookAuthEnabled: boolean;
  onLifecycle: (endpoint: LifecycleEndpoint) => void;
  onDestroy: () => void;
  onCancel: () => void;
  onKubeconfig: () => void;
  onWebhookKubeconfig: () => void;
}

/**
 * Lifecycle action row of the cluster page (deploy/clean/power/destroy/
 * cancel/kubeconfig). Presentational: the page owns the mutations and
 * confirm dialogs, this renders the permission-gated buttons.
 */
export function ClusterActions({
  isExternal,
  isExisting,
  isReady,
  running,
  hasNodes,
  canDeploy,
  canPower,
  canDeleteCluster,
  canCancel,
  canKubeconfig,
  power,
  startDisabled,
  stopDisabled,
  rebootDisabled,
  webhookKubeconfigPending,
  clusterHasKubeconfig,
  webhookAuthEnabled,
  onLifecycle,
  onDestroy,
  onCancel,
  onKubeconfig,
  onWebhookKubeconfig,
}: ClusterActionsProps) {
  const { t } = useT();
  if (isExternal) return null;
  return (
    <div className="mb-4 flex flex-wrap gap-2">
      {canDeploy ? (
        <LifecycleButton
          spec={LIFECYCLE.deploy}
          disabled={running || isReady}
          title={
            isReady
              ? "Cluster is already deployed (run Clean Cluster first to re-deploy)"
              : undefined
          }
          onClick={() => onLifecycle("deploy")}
        />
      ) : null}
      {canDeploy ? (
        <LifecycleButton
          spec={LIFECYCLE.clean}
          disabled={running || !hasNodes}
          onClick={() => onLifecycle("clean")}
        />
      ) : null}
      {canPower && !isExisting ? (
        <LifecycleButton
          spec={LIFECYCLE.start}
          disabled={startDisabled}
          title={
            power && (power.stopped ?? 0) > 0
              ? `Power on ${power.stopped} stopped VM(s)`
              : "All cluster VMs are already running"
          }
          onClick={() => onLifecycle("start")}
        />
      ) : null}
      {canPower && !isExisting ? (
        <LifecycleButton
          spec={LIFECYCLE.stop}
          disabled={stopDisabled}
          title={
            power && (power.running ?? 0) > 0
              ? `Power off ${power.running} running VM(s)`
              : "All cluster VMs are already powered off"
          }
          onClick={() => onLifecycle("stop")}
        />
      ) : null}
      {canPower && !isExisting ? (
        <LifecycleButton
          spec={LIFECYCLE.reboot}
          disabled={rebootDisabled}
          title={
            power && (power.running ?? 0) > 0
              ? `Reboot ${power.running} running VM(s)`
              : "No running VMs to reboot"
          }
          onClick={() => onLifecycle("reboot")}
        />
      ) : null}
      {canDeleteCluster ? (
        <Button
          variant="outline"
          disabled={running}
          className="gap-1.5 border-destructive/50 capitalize text-destructive hover:bg-destructive/10"
          onClick={onDestroy}
        >
          <Trash2 className="h-4 w-4" />
          {t("common.destroy")}
        </Button>
      ) : null}
      {canCancel ? (
        <Button
          variant="destructive"
          disabled={!running}
          className="gap-1.5"
          onClick={onCancel}
        >
          <Ban className="h-4 w-4" />
          {t("settings.cancel")}
        </Button>
      ) : null}
      {canKubeconfig && clusterHasKubeconfig ? (
        <Button variant="secondary" className="gap-1.5" onClick={onKubeconfig}>
          <Download className="h-4 w-4" />
          Kubeconfig
        </Button>
      ) : null}
      {canKubeconfig && webhookAuthEnabled ? (
        <Button
          variant="secondary"
          className="gap-1.5"
          disabled={webhookKubeconfigPending}
          onClick={onWebhookKubeconfig}
        >
          <Download className="h-4 w-4" />
          {t("cluster.webhook.kubeconfig")}
        </Button>
      ) : null}
    </div>
  );
}
