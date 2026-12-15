import { useEffect, useState } from "react";
import { ExternalLink, Package } from "lucide-react";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { clusterRef, type AppLink, type ClusterRecord } from "@/lib/cluster";

interface DomainRow extends AppLink {
  clusterName: string;
}

/**
 * Domain-apps modal: every URL-exposing app across all clusters
 * sharing the clicked domain (icon, name, kind/release, URL).
 * Mirrors openDomainAppsModal in legacy list.js.
 */
export function DomainAppsModal({
  domain,
  clusters,
  onClose,
}: {
  domain: string | null;
  clusters: ClusterRecord[];
  onClose: () => void;
}) {
  const { t } = useT();
  const [rows, setRows] = useState<DomainRow[] | null>(null);
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    if (!domain) {
      setRows(null);
      setFailed(false);
      return;
    }
    let cancelled = false;
    (async () => {
      const targets = clusters.filter((c) => c.domain === domain && c.kubeconfig && clusterRef(c));
      const settled = await Promise.allSettled(
        targets.map((c) =>
          api
            .get<AppLink[]>(`/api/clusters/${encodeURIComponent(clusterRef(c))}/apps/links`)
            .then((links) => ({ cluster: c, links: Array.isArray(links) ? links : [] })),
        ),
      );
      if (cancelled) return;
      const collected: DomainRow[] = [];
      let anyOk = false;
      for (const s of settled) {
        if (s.status !== "fulfilled") continue;
        anyOk = true;
        for (const link of s.value.links) {
          if (link?.url) collected.push({ ...link, clusterName: s.value.cluster.name });
        }
      }
      if (!anyOk) setFailed(true);
      else setRows(collected);
    })();
    return () => {
      cancelled = true;
    };
  }, [domain, clusters]);

  const multiCluster = rows ? new Set(rows.map((r) => r.clusterName)).size > 1 : false;

  return (
    <Dialog
      open={domain !== null}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>
            {domain ? t("cluster.domain.apps.title", { domain }) : ""}
          </DialogTitle>
        </DialogHeader>
        <div className="max-h-[60vh] overflow-y-auto">
          {failed ? (
            <p className="text-sm text-muted-foreground">{t("cluster.domain.apps.failed")}</p>
          ) : rows === null ? (
            <p className="text-sm text-muted-foreground">{t("cluster.domain.apps.loading")}</p>
          ) : rows.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t("cluster.domain.apps.empty")}</p>
          ) : (
            <div>
              {rows.map((r, idx) => {
                let host = r.url ?? "";
                try {
                  host = new URL(r.url ?? "").host || host;
                } catch {
                  /* keep raw */
                }
                return (
                  <div
                    key={`${r.appId ?? r.release ?? idx}-${r.clusterName}`}
                    className="flex items-center gap-3 border-b px-1 py-3 last:border-b-0"
                  >
                    {r.iconDataURL ? (
                      <img
                        src={r.iconDataURL}
                        alt=""
                        className="h-10 w-10 shrink-0 rounded-[10px] border border-border bg-muted object-cover"
                      />
                    ) : (
                      <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-[10px] border border-border bg-muted">
                        <Package className="h-5 w-5" />
                      </span>
                    )}
                    <div className="min-w-0">
                      <strong className="block truncate">
                        {r.appName || r.release || r.appId}
                      </strong>
                      <span className="text-xs text-muted-foreground">
                        {String(r.kind || "").toUpperCase()}
                        {r.release && r.release !== r.appName ? ` · ${r.release}` : ""}
                        {multiCluster ? ` · ${r.clusterName}` : ""}
                      </span>
                      <br />
                      <a
                        href={r.url}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="inline-flex items-center gap-1 text-sm text-primary hover:underline"
                      >
                        <ExternalLink className="h-3.5 w-3.5" />
                        {host}
                      </a>
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </DialogContent>
    </Dialog>
  );
}
