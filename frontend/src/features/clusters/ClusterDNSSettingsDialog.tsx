import { useState } from "react";
import { X, Save } from "lucide-react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import type { ClusterRecord } from "@/lib/cluster";
import { errText } from "@/lib/errors";

/**
 * DNS mapping of one cluster: the zone domain that holds its records and
 * the address app ingress hosts resolve to (VIP by default).
 */
export function ClusterDNSSettingsDialog({
  cluster,
  onClose,
}: {
  cluster: ClusterRecord | null;
  onClose: () => void;
}) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const config = (cluster?.config ?? {}) as Record<string, unknown>;
  const [domain, setDomain] = useState("");
  const [ingress, setIngress] = useState("");

  const seed = { cluster, domain: config.clusterDomain, ingress: config.ingressAddress };
  const [prevSeed, setPrevSeed] = useState(seed);
  if (prevSeed.cluster !== seed.cluster || prevSeed.domain !== seed.domain || prevSeed.ingress !== seed.ingress) {
    setPrevSeed(seed);
    if (cluster) {
      setDomain(String(config.clusterDomain ?? ""));
      setIngress(String(config.ingressAddress ?? ""));
    }
  }

  const save = useMutation({
    mutationFn: () =>
      api.put(`/api/clusters/${encodeURIComponent(cluster?.id ?? "")}/dns`, {
        domain: domain.trim(),
        ingressAddress: ingress.trim(),
      }),
    onSuccess: () => {
      toast.success(t("cluster.dns.saved"));
      void queryClient.invalidateQueries({ queryKey: ["clusters"] });
      onClose();
    },
    onError: (err) => toast.error(errText(err)),
  });

  return (
    <Dialog
      open={cluster !== null}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent className="max-w-md">
        <DialogHeader>
          <DialogTitle>
            {t("cluster.dns.title")}
            {cluster ? ` · ${cluster.name}` : ""}
          </DialogTitle>
        </DialogHeader>
        <div className="grid gap-3">
          <div className="grid gap-1.5">
            <Label>{t("cluster.dns.domain")}</Label>
            <Input
              aria-label={t("cluster.dns.domain")}
              value={domain}
              placeholder="prod.example.com"
              onChange={(e) => setDomain(e.target.value)}
            />
            <p className="text-xs text-muted-foreground">{t("cluster.dns.domain.hint")}</p>
          </div>
          <div className="grid gap-1.5">
            <Label>{t("cluster.dns.ingress")}</Label>
            <Input
              aria-label={t("cluster.dns.ingress")}
              value={ingress}
              placeholder="10.0.0.10"
              onChange={(e) => setIngress(e.target.value)}
            />
            <p className="text-xs text-muted-foreground">{t("cluster.dns.ingress.hint")}</p>
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}><X />
            {t("settings.cancel")}
          </Button>
          <Button disabled={save.isPending} onClick={() => save.mutate()}><Save />
            {t("networks.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
