import { useEffect, useState } from "react";
import { X, Save } from "lucide-react";
import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";
import { parse as parseYaml, stringify as stringifyYaml } from "yaml";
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
import {
  cleanK8sObject,
  resourceParams,
  type InspectResource,
  type K8sResourceObject,
} from "@/lib/inspect";

export interface YamlTarget {
  meta: InspectResource;
  obj: K8sResourceObject;
}

/**
 * Manifest editor shared by the K8s Resources & CRDs tab and the Structure
 * tab: highlighted YAML, client-side syntax check, PUT to the resource API
 * (read-only without write permission).
 */
export function ResourceYamlDialog({
  refLabel,
  target,
  canWrite,
  onClose,
  onSaved,
}: {
  refLabel: string;
  target: YamlTarget | null;
  canWrite: boolean;
  onClose: () => void;
  onSaved?: () => void;
}) {
  const { t } = useT();
  const [text, setText] = useState("");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!target) return;
    setError(null);
    setText(`${stringifyYaml(cleanK8sObject(target.obj.raw))}\n`);
  }, [target]);

  const save = useMutation({
    mutationFn: async () => {
      if (!target) throw new Error("no target");
      const parsedObj = parseYaml(text) as Record<string, unknown>;
      const params = resourceParams(target.meta, target.obj.namespace || "");
      return api.put(`/api/clusters/${encodeURIComponent(refLabel)}/resources?${params}`, parsedObj);
    },
    onSuccess: () => {
      if (!target) return;
      toast.success(t("inspector.updated.kind.name", { kind: target.obj.kind, name: target.obj.name }));
      onClose();
      onSaved?.();
    },
    onError: (err) => setError(errText(err, t("inspector.failed.to.update.resource"))),
  });

  const onSave = () => {
    if (!target) return;
    try {
      parseYaml(text);
    } catch (e) {
      setError(`Invalid YAML syntax: ${(e as Error).message}`);
      return;
    }
    setError(null);
    save.mutate();
  };

  return (
    <Dialog
      open={target !== null}
      onOpenChange={(next) => {
        if (!next) onClose();
      }}
    >
      <DialogContent className="flex h-[min(720px,90vh)] max-h-[90vh] w-full flex-col sm:max-w-4xl">
        <DialogHeader className="shrink-0">
          <DialogTitle>
            {target ? `Edit ${target.obj.kind}: ${target.obj.name} (YAML)` : ""}
          </DialogTitle>
        </DialogHeader>
        <div className="flex min-h-0 flex-1 flex-col gap-2">
          {error ? (
            <p className="shrink-0 rounded-md border border-destructive/50 bg-destructive/10 px-3 py-2 text-sm text-destructive">
              {error}
            </p>
          ) : null}
          <YamlEditor
            readOnly={!canWrite}
            className="min-h-0 flex-1"
            value={text}
            ariaLabel="YAML manifest"
            onChange={setText}
          />
        </div>
        <DialogFooter className="shrink-0">
          <Button variant="outline" onClick={onClose}><X />
            {t("settings.cancel")}
          </Button>
          <Button disabled={!canWrite || save.isPending} onClick={onSave}><Save />
            {save.isPending ? "Saving..." : t("inspector.save.changes")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
