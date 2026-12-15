import { useEffect, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import {
  BarrelmanScopeEditor,
  type BarrelmanInfoShape,
  type BarrelmanScopeConfigShape,
  type BarrelmanScopeResponse,
} from "./BarrelmanScopeEditor";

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
 * A barrelman scope section (cluster settings / domain detail /
 * the Barrelmen view's scope modal): loads the scope's own config,
 * edits it with BarrelmanScopeEditor, saves via PUT, and sends
 * test alerts through the scope. Scopes are unique — this section
 * only ever reads/writes its own scope's settings. The parent
 * gates rendering on the scoped read permission; `canWrite` comes
 * from the scoped write permission.
 */
export function ScopedBarrelmenSection({
  getPath,
  putPath,
  testPathBase,
  canWrite,
}: {
  /** GET endpoint for the scope config (also the query key). */
  getPath: string;
  /** PUT endpoint for the scope config. */
  putPath: string;
  /** Test endpoint prefix; the barrelman name is appended. */
  testPathBase: string;
  canWrite: boolean;
}) {
  const { t } = useT();
  const queryClient = useQueryClient();
  const [form, setForm] = useState<BarrelmanScopeConfigShape | null>(null);
  const [testingName, setTestingName] = useState<string | null>(null);

  const scopeQuery = useQuery<BarrelmanScopeResponse>({
    queryKey: ["barrelman-scope", getPath],
    queryFn: () => api.get<BarrelmanScopeResponse>(getPath),
  });
  const barrelmenQuery = useQuery<BarrelmanInfoShape[]>({
    queryKey: ["barrelmen"],
    queryFn: () => api.get<BarrelmanInfoShape[]>("/api/barrelmen"),
  });

  // Seed the form from the server copy once per endpoint.
  useEffect(() => {
    if (!scopeQuery.data) return;
    setForm({
      enabled: Boolean(scopeQuery.data.enabled),
      configs: scopeQuery.data.configs ?? {},
      rules: scopeQuery.data.rules ?? [],
      reminderIntervalMinutes: scopeQuery.data.reminderIntervalMinutes ?? 0,
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [getPath, scopeQuery.dataUpdatedAt]);

  const saveMutation = useMutation({
    mutationFn: async (value: BarrelmanScopeConfigShape) =>
      api.put<BarrelmanScopeResponse>(putPath, {
        enabled: Boolean(value.enabled),
        configs: value.configs ?? {},
        rules: (value.rules ?? []).map((r) => ({
          name: (r.name || "").trim(),
          events: r.events ?? [],
          actions: r.actions ?? [],
          minSeverity: r.minSeverity || "",
          clusters: r.clusters ?? [],
          domains: r.domains ?? [],
          targets: r.targets ?? [],
        })),
        reminderIntervalMinutes: value.reminderIntervalMinutes ?? 0,
      }),
    onSuccess: (resp) => {
      toast.success(t("barrelmen.scopeSaved"));
      setForm({
        enabled: Boolean(resp.enabled),
        configs: resp.configs ?? {},
        rules: resp.rules ?? [],
        reminderIntervalMinutes: resp.reminderIntervalMinutes ?? 0,
      });
      void queryClient.invalidateQueries({ queryKey: ["barrelman-scope", getPath] });
      void queryClient.invalidateQueries({ queryKey: ["barrelmen"] });
    },
    onError: (err) => toast.error(errText(err)),
  });

  const sendTest = async (name: string) => {
    setTestingName(name);
    try {
      await api.post(`${testPathBase}/${encodeURIComponent(name)}/test`, {});
      toast.success(t("settings.barrelmen.testSent"));
    } catch (err) {
      toast.error(errText(err));
    } finally {
      setTestingName(null);
    }
  };

  if (scopeQuery.isPending) {
    return <p className="text-sm text-muted-foreground">{t("barrelmen.loadingScope")}</p>;
  }
  if (scopeQuery.error) {
    return <p className="text-sm text-destructive">{errText(scopeQuery.error)}</p>;
  }

  return (
    <div className="grid gap-4">
      <BarrelmanScopeEditor
        value={form ?? { enabled: false, configs: {}, rules: [] }}
        onChange={setForm}
        barrelmen={barrelmenQuery.data ?? []}
        canWrite={canWrite}
        onTest={(name) => void sendTest(name)}
        testingName={testingName}
      />
      {canWrite ? (
        <div className="flex justify-end">
          <Button
            disabled={saveMutation.isPending || form === null}
            onClick={() => form && saveMutation.mutate(form)}
          >
            {t("barrelmen.saveScope")}
          </Button>
        </div>
      ) : null}
    </div>
  );
}
