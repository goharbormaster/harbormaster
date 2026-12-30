import type { BarrelmanRuleShape } from "@/features/settings/types";

export const KNOWN_RULE_EVENTS = [
  "app.install-failed",
  "app.installed",
  "app.uninstalled",
  "app.updated",
  "auth.locked-out",
  "auth.login-failed",
  "autoscaler.scale-down",
  "autoscaler.scale-failed",
  "autoscaler.scale-up",
  "baremetal.host-added",
  "baremetal.host-removed",
  "barrelman.delivery-failed",
  "cluster.created",
  "cluster.degraded",
  "cluster.deleted",
  "cluster.imported",
  "cluster.power-off",
  "cluster.power-on",
  "cluster.reachable",
  "cluster.recovered",
  "cluster.settings-updated",
  "cluster.unreachable",
  "dns.record-created",
  "dns.record-deleted",
  "dns.record-updated",
  "dns.zone-created",
  "dns.zone-deleted",
  "dns.zone-updated",
  "domain.created",
  "domain.deleted",
  "domain.updated",
  "gpu.health-degraded",
  "gpu.health-recovered",
  "group.created",
  "group.deleted",
  "group.updated",
  "job.*",
  "job.cancelled",
  "job.completed",
  "job.failed",
  "job.stalled",
  "job.started",
  "network.pool-created",
  "network.pool-deleted",
  "network.pool-updated",
  "node.added",
  "node.cordon",
  "node.drain",
  "node.remove",
  "node.uncordon",
  "oidc.mapping-updated",
  "plugin.installed",
  "plugin.removed",
  "pluto.scan-completed",
  "quartermaster.credential-created",
  "quartermaster.credential-deleted",
  "quartermaster.credential-due",
  "quartermaster.credential-rotated",
  "settings.updated",
  "tls.certificate-expiring",
  "token.created",
  "token.revoked",
  "user.created",
  "user.deleted",
  "user.updated",
  "vuln.scan-completed",
];

export const JOB_STATES = ["started", "completed", "failed", "cancelled"];

export function ruleEventValue(rule: BarrelmanRuleShape): string {
  const e = (rule.events?.[0] ?? "").trim();
  if (!e) return "__all__";
  if (KNOWN_RULE_EVENTS.includes(e)) return e;
  // Action-qualified patterns ("deploy.failed", "install.*") fold
  // into the job-state + actions dimensions for editing; the
  // backend keeps honoring the stored pattern forms via the API.
  const state = e.split(".").pop() ?? "";
  if (JOB_STATES.includes(state)) return `job.${state}`;
  if (e.endsWith(".*")) return e;
  return "__all__";
}

export function ruleActionsValue(rule: BarrelmanRuleShape): string[] {
  if (rule.actions?.length) return rule.actions;
  const e = (rule.events?.[0] ?? "").trim();
  if (e && !e.startsWith("job.") && !e.startsWith("autoscaler.")) {
    const action = e.split(".")[0];
    if (action && action !== "*") return [action];
  }
  return [];
}
