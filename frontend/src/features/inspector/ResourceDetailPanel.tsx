import { type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { StatusBadge } from "@/components/StatusBadge";
import { HighlightedYaml } from "@/components/YamlEditor";
import { api } from "@/lib/api";
import { CLUSTER_STATUS } from "@/lib/cluster";

/** Kubernetes Event row from GET /api/clusters/{id}/events. */
interface ResourceEvent {
  type: string;
  reason: string;
  message: string;
  source?: string;
  count: number;
  firstSeen?: string;
  lastSeen?: string;
}

/** Compact Lens-style age: 42s, 5m, 3h, 2d. */
function eventAge(iso?: string): string {
  if (!iso) return "—";
  const ms = Date.now() - new Date(iso).getTime();
  if (!Number.isFinite(ms) || ms < 0) return "now";
  const s = Math.floor(ms / 1000);
  if (s < 60) return `${s}s`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m}m`;
  const h = Math.floor(m / 60);
  if (h < 24) return `${h}h`;
  return `${Math.floor(h / 24)}d`;
}

/**
 * Maps a raw k8s status string (conditions, "Ready: 1/1", truncated
 * status JSON) to a StatusBadge tone key. The raw text is kept as the
 * badge label.
 */
export function entityBadgeStatus(status: string): string {
  const s = status.trim();
  const ready = s.match(/^Ready:\s*(\d+)\/(\d+)$/);
  if (ready) return ready[1] === ready[2] ? CLUSTER_STATUS.READY : CLUSTER_STATUS.DEGRADED;
  const cond = s.match(/^([A-Za-z]+)=(True|False)$/);
  if (cond) {
    const positive = ["Available", "Ready", "Established", "Bound", "Complete", "Accepted"].includes(cond[1]);
    if (!positive) return CLUSTER_STATUS.UNKNOWN;
    return cond[2] === "True" ? CLUSTER_STATUS.READY : CLUSTER_STATUS.FAILED;
  }
  const lower = s.toLowerCase();
  if (/(failed|error|crashloop|imagepull|deadline|unschedulable|evicted)/.test(lower)) {
    return CLUSTER_STATUS.FAILED;
  }
  if (lower === "running") return CLUSTER_STATUS.RUNNING;
  if (s === "Ready" || /(succeeded|completed|success|bound|active)/.test(lower)) {
    return CLUSTER_STATUS.READY;
  }
  if (/(pending|creating|terminating|progressing|waiting|containercreating)/.test(lower)) {
    return CLUSTER_STATUS.DEGRADED;
  }
  return CLUSTER_STATUS.UNKNOWN;
}

/**
 * Shared resource detail panel (K8s Resources & CRDs tab, Structure tab):
 * kind/version header, status badge, namespace/age, labels **and**
 * annotations chips, caller actions and the highlighted YAML.
 */
export function ResourceDetailPanel({
  kind,
  group,
  version,
  name,
  namespace,
  refLabel,
  age,
  status,
  labels,
  annotations,
  yaml,
  actions,
  onClose,
  className,
}: {
  kind: string;
  group?: string;
  version?: string;
  name: string;
  namespace?: string;
  /** Cluster id/name; enables the events table when set. */
  refLabel?: string;
  age?: string;
  status?: string;
  labels?: [string, string][];
  annotations?: [string, string][];
  yaml?: string | null;
  actions?: ReactNode;
  onClose?: () => void;
  className?: string;
}) {
  // Events of the selected object; the table stays hidden without a cluster.
  const { data: events = [] } = useQuery({
    queryKey: ["resource-events", refLabel, kind, name, namespace],
    queryFn: () =>
      api.get<ResourceEvent[]>(
        `/api/clusters/${encodeURIComponent(refLabel!)}/events?${new URLSearchParams({
          kind,
          name,
          namespace: namespace ?? "",
        })}`,
      ),
    enabled: Boolean(refLabel && name),
    staleTime: 15_000,
  });

  const chips = (entries: [string, string][] | undefined) =>
    entries && entries.length > 0 ? (
      <div className="flex flex-col gap-1">
        {entries.map(([k, v]) => (
          <span
            key={k}
            title={`${k}=${v}`}
            className="w-full truncate rounded bg-muted px-1.5 py-0.5 font-mono text-[10px]"
          >
            {k}={v}
          </span>
        ))}
      </div>
    ) : (
      <p className="text-sm text-muted-foreground">—</p>
    );

  return (
    <aside className={className ?? "w-full shrink-0 rounded-lg border bg-card p-4 xl:w-80"}>
      <div className="mb-1 flex items-start justify-between gap-2">
        <div className="min-w-0">
          <p className="text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
            {kind}
            {group || version ? ` · ${group ? `${group}/` : ""}${version || ""}` : ""}
          </p>
          <h4 className="break-all text-base font-bold">{name}</h4>
        </div>
        {onClose ? (
          <Button variant="ghost" size="icon-sm" aria-label="Close details" onClick={onClose}>
            <X className="h-4 w-4" />
          </Button>
        ) : null}
      </div>
      {status ? (
        <div className="mt-2">
          <StatusBadge status={entityBadgeStatus(status)} label={status} />
        </div>
      ) : null}

      {events.length > 0 ? (
        <div className="mt-3">
          <p className="mb-1.5 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
            Events
          </p>
          <div className="max-h-44 overflow-auto rounded-md border">
            <table className="w-full text-left text-xs">
              <thead className="sticky top-0 z-10 bg-muted text-[10px] tracking-wide text-muted-foreground uppercase">
                <tr>
                  <th className="px-2 py-1 font-medium">Summary</th>
                  <th className="w-10 px-1 py-1 text-right font-medium">Count</th>
                  <th className="w-12 px-2 py-1 text-right font-medium">Age</th>
                </tr>
              </thead>
              <tbody>
                {events.map((ev, i) => (
                  <tr key={`${ev.reason}-${i}`} className="border-t align-top">
                    <td className="px-2 py-1">
                      <span
                        className={`mr-1.5 inline-block h-3 w-0.5 shrink-0 rounded-full ${
                          ev.type === "Warning" ? "bg-destructive" : "bg-muted-foreground/50"
                        }`}
                      />
                      <span title={ev.reason}>{ev.message || ev.reason}</span>
                    </td>
                    <td className="px-1 py-1 text-right tabular-nums">{ev.count}</td>
                    <td className="px-2 py-1 text-right whitespace-nowrap text-muted-foreground tabular-nums">
                      {eventAge(ev.lastSeen)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      ) : null}

      <dl className="mt-3 grid grid-cols-[110px_1fr] gap-x-3 gap-y-1.5 text-sm">
        <dt className="text-muted-foreground">Namespace</dt>
        <dd className="break-words">{namespace || "cluster-scoped"}</dd>
        <dt className="text-muted-foreground">Age</dt>
        <dd>{age || "—"}</dd>
      </dl>

      <p className="mt-4 mb-1.5 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
        Labels
      </p>
      {chips(labels)}

      <p className="mt-4 mb-1.5 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
        Annotations
      </p>
      {chips(annotations)}

      {actions ? <div className="mt-4 flex flex-wrap gap-1.5">{actions}</div> : null}

      {yaml ? (
        <>
          <p className="mt-4 mb-1.5 text-[11px] font-semibold tracking-wider text-muted-foreground uppercase">
            YAML
          </p>
          <HighlightedYaml code={yaml} />
        </>
      ) : null}
    </aside>
  );
}
