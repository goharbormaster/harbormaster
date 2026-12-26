import { useEffect, useRef, useState, useCallback } from "react";
import { RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { LogLines } from "@/components/LogLines";
import { api } from "@/lib/api";
import { errText } from "@/lib/errors";
import type { InspectResource, K8sResourceObject } from "@/lib/inspect";

interface PodLogsData {
  pods?: string[];
  selectedPod?: string;
  containers?: string[];
  logs?: string;
}

export interface LogsTarget {
  meta: InspectResource;
  obj: K8sResourceObject;
}

/**
 * Pod/workload logs modal of the resources tab: pod and container pickers,
 * refresh, and the streamed log body. Owns the log state; the parent only
 * tracks which object was opened.
 */
export function ResourceLogsDialog({
  refLabel,
  target,
  onClose,
}: {
  refLabel: string;
  target: LogsTarget | null;
  onClose: () => void;
}) {
  const [pod, setPod] = useState("");
  const [container, setContainer] = useState("");
  const [body, setBody] = useState("");
  const [pods, setPods] = useState<string[]>([]);
  const [containers, setContainers] = useState<string[]>([]);
  const abortRef = useRef<AbortController | null>(null);

  const fetchLogs = useCallback(async (nextPod: string, nextContainer: string) => {
    if (!target) return;
    abortRef.current?.abort();
    const controller = new AbortController();
    abortRef.current = controller;
    setBody("Fetching logs...");
    const params = new URLSearchParams({
      group: target.meta.group || "",
      version: target.meta.version || "",
      resource: target.meta.name || "",
      namespace: target.obj.namespace || "default",
      object: target.obj.name,
      pod: nextPod,
      container: nextContainer,
      tail: "300",
    });
    try {
      const data = await api.get<PodLogsData>(
        `/api/clusters/${encodeURIComponent(refLabel)}/logs?${params}`,
        { signal: controller.signal },
      );
      setPods(data.pods || []);
      if (data.selectedPod) setPod(data.selectedPod);
      const nextContainers = data.containers || [];
      setContainers(nextContainers);
      // Keep the picker showing what the backend actually streamed: the
      // requested container if it exists on this pod, else the first one.
      setContainer(nextContainer && nextContainers.includes(nextContainer) ? nextContainer : (nextContainers[0] ?? ""));
      setBody(data.logs || "(No logs output yet)");
    } catch (err) {
      if ((err as Error).name === "AbortError") return;
      setBody(`Error: ${errText(err, "Failed to load logs")}`);
    }
  }, [target, refLabel]);

  // Opening another object starts from the first pod/container.
  useEffect(() => {
    if (!target) return;
    setPod("");
    setContainer("");
    void fetchLogs("", "");
    return () => abortRef.current?.abort();
  }, [target, fetchLogs]);

  return (
    <Dialog
      open={target !== null}
      onOpenChange={(next) => {
        if (!next) {
          abortRef.current?.abort();
          onClose();
        }
      }}
    >
      <DialogContent className="max-w-3xl sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>
            {target
              ? `Logs (${target.obj.kind}): ${target.obj.namespace || "default"}/${target.obj.name}`
              : ""}
          </DialogTitle>
        </DialogHeader>
        <div className="grid gap-3">
          <div className="flex flex-wrap items-center gap-2">
            {pods.length > 1 ? (
              <Select
                value={pod}
                items={pods.map((p) => ({ value: p, label: p }))}
                onValueChange={(next) => {
                  if (next) {
                    setPod(next);
                    // Another pod may not have the selected container; let
                    // the backend pick that pod's first one.
                    setContainer("");
                    void fetchLogs(next, "");
                  }
                }}
              >
                <SelectTrigger className="w-64" aria-label="Pod">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {pods.map((p) => (
                    <SelectItem key={p} value={p}>
                      {p}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : null}
            {containers.length > 1 ? (
              <Select
                value={container}
                items={containers.map((c) => ({ value: c, label: c }))}
                onValueChange={(next) => {
                  if (next !== null) {
                    setContainer(next);
                    void fetchLogs(pod, next);
                  }
                }}
              >
                <SelectTrigger className="w-52" aria-label="Container">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {containers.map((c) => (
                    <SelectItem key={c} value={c}>
                      {c}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            ) : null}
            <Button
              variant="outline"
              size="sm"
              className="gap-1"
              onClick={() => void fetchLogs(pod, container)}
            >
              <RefreshCw className="h-3.5 w-3.5" />
              Refresh
            </Button>
          </div>
          <LogLines text={body} className="max-h-[55vh]" />
        </div>
      </DialogContent>
    </Dialog>
  );
}
