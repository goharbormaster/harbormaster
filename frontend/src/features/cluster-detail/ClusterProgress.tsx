import { useT } from "@/i18n";
import { Card, CardContent } from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { ACTION_STEPS, normalizeStatus } from "@/lib/cluster";
import type { ClusterJobStatus } from "@/lib/cluster";
import { cn } from "@/lib/utils";

/**
 * Job progress card of the cluster page: stage, percentage, bar and the
 * step list of the running action. App installs/updates and scans have
 * their own views, so they render nothing here.
 */
export function ClusterProgress({
  jobStatus,
  running,
}: {
  jobStatus?: ClusterJobStatus;
  running: boolean;
}) {
  const { t } = useT();
  const action = normalizeStatus(jobStatus?.action);
  const state = normalizeStatus(jobStatus?.state) || "idle";
  const isCompleted = state === "completed";
  // Cluster lifecycle only: app installs, bundle installs, upgrades and
  // scans have their own views (the Apps tab / Logs).
  const appActions = ["install", "update", "uninstall", "bundle-install", "k8s-upgrade", "vuln-scan"];
  const visible =
    !appActions.includes(action) && (running || state === "failed" || state === "cancelled");
  if (!visible) return null;

  const pct = Math.min(100, Math.max(0, Number(jobStatus?.progress ?? (isCompleted ? 100 : 0)) || 0));
  // Only actions with a defined step list show steps: backup/restore and
  // other jobs have their own stage text, and borrowing deploy's steps
  // would label them "Create VMs / Bootstrap K8s".
  const steps = ACTION_STEPS[action] ?? [];
  let activeIdx = -1;
  if (running && !isCompleted) {
    for (let i = steps.length - 1; i >= 0; i--) {
      if (pct >= steps[i].threshold) {
        activeIdx = i;
        break;
      }
    }
  }

  return (
    <Card className="mb-4">
      <CardContent className="pt-4">
        <div className="mb-2 flex items-center justify-between gap-3">
          <span className="text-sm font-medium">
            {jobStatus?.stage ? t(jobStatus.stage) : state === "idle" ? t("common.idle") : state}
          </span>
          <span className="font-mono text-sm">{pct}%</span>
        </div>
        <Progress
          value={pct}
          className="mb-3"
          tone={isCompleted ? "success" : state === "failed" || state === "cancelled" ? "error" : "default"}
        />
        {steps.length ? (
          <ol className="flex flex-wrap gap-x-4 gap-y-1">
            {steps.map((step, idx) => {
              const done = isCompleted || (activeIdx !== -1 && idx < activeIdx);
              const active = idx === activeIdx;
              return (
                <li
                  key={step.label}
                  className={cn(
                    "text-xs",
                    done && "text-[var(--success)]",
                    active && "font-semibold text-primary",
                    !done && !active && "text-muted-foreground",
                  )}
                >
                  {t(step.label)}
                </li>
              );
            })}
          </ol>
        ) : null}
      </CardContent>
    </Card>
  );
}
