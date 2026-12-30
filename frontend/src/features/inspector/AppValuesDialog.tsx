import { useState } from "react";
import { X, Save } from "lucide-react";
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
import { YamlEditor } from "@/components/YamlEditor";
import { useT } from "@/i18n";
import { api } from "@/lib/api";
import { errText } from "@/lib/errors";

export interface AppValuesTarget {
  namespace: string;
  release: string;
  /** Catalog app behind the release (the chart used for the upgrade). */
  appId?: string;
}

/**
 * Values editor for an installed Helm release: loads the user-supplied
 * values (helm get values) and saves them through the app update job.
 */
export function AppValuesDialog({
  refLabel,
  target,
  onClose,
}: {
  refLabel: string;
  target: AppValuesTarget | null;
  onClose: () => void;
}) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [valuesYaml, setValuesYaml] = useState("");
  const base = `/api/clusters/${encodeURIComponent(refLabel)}/apps/${encodeURIComponent(target?.namespace ?? "")}/${encodeURIComponent(target?.release ?? "")}`;

  const valuesQuery = useQuery<{ values?: string }>({
    queryKey: ["app-values", refLabel, target?.namespace, target?.release],
    queryFn: () => api.get<{ values?: string }>(`${base}/values`),
    enabled: target !== null,
    retry: false,
  });

  const [prevValues, setPrevValues] = useState(valuesQuery.data);
  if (valuesQuery.data !== prevValues) {
    setPrevValues(valuesQuery.data);
    if (valuesQuery.data) setValuesYaml(valuesQuery.data.values ?? "");
  }

  const saveMutation = useMutation({
    mutationFn: () =>
      api.post(`${base}/values`, {
        appId: target?.appId ?? target?.release ?? "",
        valuesYaml,
      }),
    onSuccess: () => {
      toast.success(t("apps.values.saved"));
      void queryClient.invalidateQueries({ queryKey: ["cluster-apps", refLabel] });
      onClose();
    },
    onError: (err) => toast.error(errText(err)),
  });

  return (
    <Dialog
      open={target !== null}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent className="sm:max-w-4xl">
        <DialogHeader>
          <DialogTitle>
            {t("apps.values.title")}
            {target ? ` · ${target.namespace}/${target.release}` : ""}
          </DialogTitle>
        </DialogHeader>
        {valuesQuery.isPending ? (
          <p className="text-sm text-muted-foreground">{t("common.loading")}</p>
        ) : valuesQuery.isError ? (
          <p className="text-sm text-destructive">{errText(valuesQuery.error)}</p>
        ) : (
          <YamlEditor
            className="h-[62vh]"
            value={valuesYaml}
            ariaLabel={t("apps.values.title")}
            onChange={setValuesYaml}
          />
        )}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}><X />
            {t("settings.cancel")}
          </Button>
          <Button
            disabled={saveMutation.isPending || valuesQuery.isError || !target}
            onClick={() => saveMutation.mutate()}
          ><Save />
            {t("networks.save")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
