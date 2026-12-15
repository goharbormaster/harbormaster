import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Textarea } from "@/components/ui/textarea";
import { useT } from "@/i18n";
import { api, ApiError } from "@/lib/api";
import { PERMS, usePermission } from "@/lib/perms";
import { useQuartermasters, type QuartermasterEntry } from "@/features/quartermaster/QuartermasterSelect";
import { ConfirmDialog, type ConfirmOptions } from "@/features/clusters/ConfirmDialog";

const USER_KINDS = ["ssh-password", "ssh-private-key", "generic-secret", "api-token"] as const;

/**
 * Quartermaster view (top-level nav): HarborMaster's encrypted credential vault. Secrets
 * are write-only (create/rotate send the value; it can never be
 * read back). System records (HarborMaster-generated) are listed
 * for visibility but cannot be rotated or deleted here.
 */
export function QuartermasterView() {
  const { t } = useT();
  const queryClient = useQueryClient();
  const canRead = usePermission(PERMS.quartermasterRead);
  const canWrite = usePermission(PERMS.quartermasterWrite);
  const [name, setName] = useState("");
  const [kind, setKind] = useState<string>("ssh-password");
  const [secret, setSecret] = useState("");
  const [rotateSecrets, setRotateSecrets] = useState<Record<string, string>>({});
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);

  const query = useQuartermasters();
  const credentials = query.data ?? [];

  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ["quartermasters"] });
  const errToast = (err: unknown, fallbackKey: string) =>
    toast.error(err instanceof ApiError ? err.body : t(fallbackKey));

  const createMutation = useMutation({
    mutationFn: async () =>
      api.post<QuartermasterEntry>("/api/quartermasters", {
        name: name.trim(),
        kind,
        secret,
      }),
    onSuccess: () => {
      toast.success(t("quartermaster.created"));
      setName("");
      setSecret("");
      invalidate();
    },
    onError: (err) => errToast(err, "credentials.created"),
  });

  const rotateMutation = useMutation({
    mutationFn: async (vars: { id: string; secret: string }) =>
      api.post<QuartermasterEntry>(`/api/quartermasters/${encodeURIComponent(vars.id)}/rotate`, {
        secret: vars.secret,
      }),
    onSuccess: () => {
      toast.success(t("quartermaster.rotated"));
      setRotateSecrets({});
      invalidate();
    },
    onError: (err) => errToast(err, "credentials.rotated"),
  });

  const deleteMutation = useMutation({
    mutationFn: async (id: string) =>
      api.del(`/api/quartermasters/${encodeURIComponent(id)}`),
    onSuccess: () => {
      toast.success(t("quartermaster.deleted"));
      invalidate();
    },
    onError: (err) => errToast(err, "credentials.deleted"),
  });

  const askDelete = (cred: QuartermasterEntry) =>
    setConfirm({
      title: t("quartermaster.delete"),
      message: t("quartermaster.delete.confirm", { name: cred.name }),
      confirmText: t("quartermaster.delete"),
      variant: "danger",
      onConfirm: () => deleteMutation.mutate(cred.id),
    });

  if (!canRead) {
    return (
      <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
        <div className="rounded-lg border bg-card p-5">
          <p className="text-sm text-muted-foreground">{t("quartermaster.read.required")}</p>
        </div>
      </main>
    );
  }

  const kindLabel = (k: string) => {
    const key = `quartermaster.kind.${k}`;
    const label = t(key);
    return label === key ? k : label;
  };

  return (
    <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
      <div className="rounded-lg border bg-card p-5">
        <div className="mb-4 flex flex-wrap items-start justify-between gap-2">
          <div>
            <h1 className="text-lg font-semibold">{t("quartermaster.title")}</h1>
            <span className="text-sm text-muted-foreground">{t("quartermaster.description")}</span>
          </div>
        </div>
      <div className="grid gap-4">
      <section className="rounded-lg border p-4">

        <div className="grid gap-3 sm:grid-cols-2">
          <div className="grid gap-1.5">
            <Label>{t("quartermaster.name")}</Label>
            <Input
              value={name}
              disabled={!canWrite}
              placeholder="prod-ssh-root"
              aria-label={t("quartermaster.name")}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          <div className="grid gap-1.5">
            <Label>{t("quartermaster.kind")}</Label>
            <Select
              value={kind}
              items={USER_KINDS.map((k) => ({ value: k, label: kindLabel(k) }))}
              disabled={!canWrite}
              onValueChange={(v) => v && setKind(v)}
            >
              <SelectTrigger className="w-full" aria-label={t("quartermaster.kind")}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {USER_KINDS.map((k) => (
                  <SelectItem key={k} value={k}>
                    {kindLabel(k)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid gap-1.5 sm:col-span-2">
            <Label>{t("quartermaster.secret")}</Label>
            {kind === "ssh-private-key" ? (
              <Textarea
                rows={4}
                spellCheck={false}
                className="font-mono text-xs"
                placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
                value={secret}
                disabled={!canWrite}
                aria-label={t("quartermaster.secret")}
                onChange={(e) => setSecret(e.target.value)}
              />
            ) : (
              <Input
                type="password"
                autoComplete="new-password"
                placeholder="••••••••"
                value={secret}
                disabled={!canWrite}
                aria-label={t("quartermaster.secret")}
                onChange={(e) => setSecret(e.target.value)}
              />
            )}
          </div>
        </div>
        <div className="mt-3 flex justify-end">
          <Button
            disabled={!canWrite || !name.trim() || !secret || createMutation.isPending}
            onClick={() => createMutation.mutate()}
          >
            {t("quartermaster.create")}
          </Button>
        </div>
      </section>

      <section className="rounded-lg border p-4">
        {query.isPending ? (
          <p className="text-sm text-muted-foreground">{t("common.loading")}</p>
        ) : credentials.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t("quartermaster.empty")}</p>
        ) : (
          <div className="grid gap-3">
            {credentials.map((cred) => (
              <div key={cred.id} className="rounded-lg border p-3">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-semibold">{cred.name}</span>
                  <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] font-semibold tracking-wide uppercase">
                    {kindLabel(cred.kind)}
                  </span>
                  {cred.system ? (
                    <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] font-semibold tracking-wide uppercase">
                      {t("quartermaster.system")}
                    </span>
                  ) : null}
                  <span className="text-xs text-muted-foreground">
                    {t("quartermaster.updated")} {cred.updatedAt?.slice(0, 10) || ""}
                  </span>
                </div>
                {!cred.system && canWrite ? (
                  <div className="mt-2 flex gap-1">
                    <Input
                      type="password"
                      autoComplete="new-password"
                      placeholder="••••••••"
                      value={rotateSecrets[cred.id] ?? ""}
                      aria-label={t("quartermaster.secret")}
                      onChange={(e) =>
                        setRotateSecrets((s) => ({ ...s, [cred.id]: e.target.value }))
                      }
                    />
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={!rotateSecrets[cred.id] || rotateMutation.isPending}
                      onClick={() =>
                        rotateMutation.mutate({ id: cred.id, secret: rotateSecrets[cred.id] ?? "" })
                      }
                    >
                      {t("quartermaster.rotate")}
                    </Button>
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      disabled={deleteMutation.isPending}
                      onClick={() => askDelete(cred)}
                    >
                      {t("quartermaster.delete")}
                    </Button>
                  </div>
                ) : null}
              </div>
            ))}
          </div>
        )}
      </section>

      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
      </div>
      </div>
    </main>
  );
}
