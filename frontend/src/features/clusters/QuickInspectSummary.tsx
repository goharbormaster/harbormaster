import { Stat } from "@/components/Stat";
import { useT } from "@/i18n";
import type { QuickInspect } from "@/lib/cluster";

/**
 * Capacity / network / platform summary of a quick inspection.
 * Live apiserver capacity wins over the VM-pool allocation (imported and
 * external clusters have no pools to allocate from).
 */
export function QuickInspectSummary({ data }: { data: QuickInspect | undefined }) {
  const { t } = useT();
  if (!data) return null;

  const k8sVer = data.k8sVersion || data.targetK8sVersion || "";
  const live = !!data.metrics?.source;
  const liveCPU = data.metrics?.cpuTotalCores ?? 0;
  const liveMemBytes = data.metrics?.memTotalBytes ?? 0;
  const hasLiveCapacity = live && (liveCPU > 0 || liveMemBytes > 0);
  const cpu = hasLiveCapacity ? Math.round(liveCPU) : (data.totalCPUs ?? 0);
  const ramGb = hasLiveCapacity
    ? (liveMemBytes / 1024 ** 3).toFixed(1)
    : data.totalRAMMB
      ? (data.totalRAMMB / 1024).toFixed(1)
      : "0.0";
  const pods = live
    ? `${data.metrics?.runningPods ?? 0} / ${data.metrics?.podCapacity ?? 0}`
    : "—";
  const gpus = live ? (data.metrics?.gpuTotal ?? 0) : 0;

  return (
    <dl className="grid grid-cols-2 gap-3 rounded-lg border bg-card p-3 sm:grid-cols-3">
      <Stat
        label={hasLiveCapacity ? t("common.capacity.live") : t("common.allocated.compute")}
        value={`${cpu} vCPU · ${ramGb} GB${gpus > 0 ? ` · ${gpus} GPU` : ""}`}
      />
      <Stat label={t("common.pods")} value={pods} />
      <Stat label={t("common.control.vip.cidr")} value={data.controlVIP || "—"} />
      <Stat label="Pod CIDR" value={data.podCIDR || "—"} />
      <Stat label={t("common.platform.k8s")} value={data.platform || "—"} />
      <Stat label="Kubernetes" value={k8sVer || "—"} />
    </dl>
  );
}
