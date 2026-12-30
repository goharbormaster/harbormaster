import { useMemo, useState, memo } from "react";
import { X, Plug } from "lucide-react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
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
import { Textarea } from "@/components/ui/textarea";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { errText } from "@/lib/errors";
import type { ClusterRecord } from "@/lib/cluster";
import { cn } from "@/lib/utils";

/**
 * Import (external) cluster modal: name + kubeconfig file/paste,
 * duplicate-name check, POST /api/clusters/import. Mirrors legacy
 * frontend/js/cluster/import_modal.js.
 */
function ImportClusterModalInner({
  open,
  onClose,
  onImported,
}: {
  open: boolean;
  onClose: () => void;
  onImported?: () => void;
}) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [name, setName] = useState("");
  const [kubeconfig, setKubeconfig] = useState("");
  const [clusterDomain, setClusterDomain] = useState("");
  const [submitting, setSubmitting] = useState(false);

  const clustersQuery = useQuery<ClusterRecord[]>({
    queryKey: ["clusters"],
    queryFn: () => api.get<ClusterRecord[]>("/api/clusters"),
    enabled: open,
  });

  const [prevOpen, setPrevOpen] = useState(open);
  if (open !== prevOpen) {
    setPrevOpen(open);
    if (open) {
      setName("");
      setKubeconfig("");
      setClusterDomain("");
    }
  }

  const existingNames = useMemo(
    () => new Set((clustersQuery.data ?? []).map((c) => String(c.name || "").toLowerCase())),
    [clustersQuery.data],
  );
  const nameDuplicate =
    name.trim() !== "" && existingNames.has(name.trim().toLowerCase());

  const importMutation = useMutation({
    mutationFn: async () =>
      api.post("/api/clusters/import", {
        name: name.trim(),
        kubeconfig: kubeconfig.trim(),
        clusterDomain: clusterDomain.trim(),
      }),
    onSuccess: () => {
      toast.success(t("cluster.cluster.imported.successfully.name", { name: name.trim() }));
      onClose();
      onImported?.();
      void queryClient.invalidateQueries({ queryKey: ["clusters"] });
    },
    onSettled: () => setSubmitting(false),
    onError: (err) => {
      toast.error(errText(err, t("common.failed")));
    },
  });

  const onFile = async (file: File | undefined) => {
    if (!file) return;
    const text = await file.text();
    setKubeconfig(text);
    if (!name.trim()) {
      setName(file.name.replace(/\.(yaml|yml|conf|config|kubeconfig)$/i, ""));
    }
  };

  const onSubmit = () => {
    if (!name.trim()) {
      toast.warning("Please enter a cluster name");
      return;
    }
    if (nameDuplicate) return;
    if (!kubeconfig.trim()) {
      toast.warning("Please upload or paste a kubeconfig");
      return;
    }
    setSubmitting(true);
    importMutation.mutate();
  };

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="max-w-xl">
        <DialogHeader>
          <DialogTitle>{t("common.add.external.kubernetes.cluster")}</DialogTitle>
        </DialogHeader>
        <div className="grid gap-4">
          <p className="text-sm text-muted-foreground">
            {t("common.kubeconfig.2")} — EKS, GKE, AKS, k3s, bare-metal.
          </p>
          <div className="grid gap-1.5">
            <Label>{t("common.cluster.display.name")}</Label>
            <Input
              value={name}
              placeholder="prod-cluster"
              aria-label={t("common.cluster.display.name")}
              aria-invalid={nameDuplicate || undefined}
              className={cn(nameDuplicate && "border-destructive")}
              onChange={(e) => setName(e.target.value)}
            />
            {nameDuplicate ? (
              <p role="alert" className="text-xs text-destructive">
                {t("cluster.cluster.with.this.name.already.exists")}
              </p>
            ) : null}
          </div>
          <div className="grid gap-1.5">
            <Label>{t("cluster.dns.domain.optional")}</Label>
            <Input
              value={clusterDomain}
              placeholder="prod.example.com"
              aria-label={t("cluster.dns.domain.optional")}
              onChange={(e) => setClusterDomain(e.target.value)}
            />
            <p className="text-xs text-muted-foreground">{t("cluster.dns.domain.hint")}</p>
          </div>
          <div className="grid gap-1.5">
            <Label>{t("common.upload.kubeconfig.file")}</Label>
            <Input
              type="file"
              accept=".yaml,.yml,.conf,.config,text/plain"
              aria-label={t("common.upload.kubeconfig.file")}
              onChange={(e) => {
                void onFile(e.target.files?.[0]);
              }}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("common.or.paste.kubeconfig.yaml")}</Label>
            <Textarea
              rows={9}
              spellCheck={false}
              placeholder={"apiVersion: v1\nkind: Config\nclusters: ..."}
              value={kubeconfig}
              aria-label={t("common.or.paste.kubeconfig.yaml")}
              onChange={(e) => setKubeconfig(e.target.value)}
            />
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}><X />
            {t("settings.cancel")}
          </Button>
          <Button disabled={submitting || nameDuplicate} onClick={onSubmit}><Plug />
            {submitting ? "Connecting..." : t("common.add.cluster.2")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export const ImportClusterModal = memo(ImportClusterModalInner);
