import { useEffect, useState } from "react";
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
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import { cn } from "@/lib/utils";

interface OidcInfo {
  configured?: boolean;
  issuer?: string;
  clientId?: string;
}

function errText(err: unknown): string {
  if (err instanceof ApiError) {
    try {
      const parsed = JSON.parse(err.body) as { error?: string };
      return parsed.error ?? err.body;
    } catch {
      return err.body;
    }
  }
  return err instanceof Error ? err.message : String(err);
}

/**
 * Connect an existing cluster via OIDC: registers an external
 * cluster whose kubeconfig uses HarborMaster's credential helper
 * (exec plugin). When no brokered credential exists yet for the
 * issuer, the broker login is opened in a new tab; the cluster
 * flips to Ready automatically once it completes.
 */
export function OidcConnectModal({
  open,
  onClose,
  onConnected,
}: {
  open: boolean;
  onClose: () => void;
  onConnected?: () => void;
}) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [name, setName] = useState("");
  const [server, setServer] = useState("");
  const [issuer, setIssuer] = useState("");
  const [domain, setDomain] = useState("");
  const [caData, setCaData] = useState("");
  const [insecure, setInsecure] = useState(false);

  const infoQuery = useQuery<OidcInfo>({
    queryKey: ["oidc-info"],
    queryFn: () => api.get<OidcInfo>("/api/auth/oidc/info"),
    enabled: open,
  });

  useEffect(() => {
    if (open && infoQuery.data?.issuer && !issuer) {
      setIssuer(infoQuery.data.issuer);
    }
    // Prefill once per open (issuer state intentionally not a dep).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, infoQuery.data]);

  const connectMutation = useMutation({
    mutationFn: async () =>
      api.post<{ cluster?: { name?: string }; brokerLoginUrl?: string }>(
        "/api/clusters/oidc/connect",
        {
          name: name.trim(),
          server: server.trim(),
          issuer: issuer.trim(),
          domain: domain.trim(),
          certificateAuthorityData: caData.trim(),
          insecureSkipTlsVerify: insecure,
        },
      ),
    onSuccess: (resp) => {
      void queryClient.invalidateQueries({ queryKey: ["clusters"] });
      onConnected?.();
      if (resp.brokerLoginUrl) {
        toast.info(t("cluster.oidc.broker.hint"));
        window.open(resp.brokerLoginUrl, "_blank", "noopener");
      } else {
        toast.success(t("cluster.oidc.connected", { name: resp.cluster?.name || name.trim() }));
      }
      onClose();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const canSubmit =
    name.trim() !== "" && server.trim() !== "" && issuer.trim() !== "";

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-w-lg">
        <DialogHeader>
          <DialogTitle>{t("cluster.oidc.title")}</DialogTitle>
        </DialogHeader>
        <div className="grid gap-3">
          <p className="text-sm text-muted-foreground">{t("cluster.oidc.description")}</p>
          <div className="grid gap-1.5">
            <Label>{t("common.cluster.name")}</Label>
            <Input
              value={name}
              placeholder="prod-cluster"
              aria-label={t("common.cluster.name")}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("cluster.oidc.server")}</Label>
            <Input
              value={server}
              placeholder="https://192.0.2.250:6443"
              aria-label={t("cluster.oidc.server")}
              onChange={(e) => setServer(e.target.value)}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("cluster.oidc.issuer")}</Label>
            <Input
              value={issuer}
              placeholder="https://keycloak.example.com/realms/prod"
              aria-label={t("cluster.oidc.issuer")}
              onChange={(e) => setIssuer(e.target.value)}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("common.cluster.domain")}</Label>
            <Input
              value={domain}
              placeholder={t("cluster.oidc.domain.hint")}
              aria-label={t("common.cluster.domain")}
              onChange={(e) => setDomain(e.target.value)}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("cluster.oidc.ca")}</Label>
            <Textarea
              rows={3}
              spellCheck={false}
              value={caData}
              placeholder="-----BEGIN CERTIFICATE-----"
              aria-label={t("cluster.oidc.ca")}
              onChange={(e) => setCaData(e.target.value)}
            />
          </div>
          <label className="inline-flex cursor-pointer items-center gap-2 text-sm">
            <Checkbox
              checked={insecure}
              aria-label={t("cluster.oidc.insecure")}
              onCheckedChange={(v) => setInsecure(v === true)}
            />
            {t("cluster.oidc.insecure")}
          </label>
          <p className={cn("text-xs text-muted-foreground")}>
            {t("cluster.oidc.broker.hint")}
          </p>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t("settings.cancel")}
          </Button>
          <Button
            disabled={!canSubmit || connectMutation.isPending}
            onClick={() => connectMutation.mutate()}
          >
            {t("cluster.oidc.submit")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
