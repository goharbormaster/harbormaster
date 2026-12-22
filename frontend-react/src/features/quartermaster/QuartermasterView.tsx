import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound, Link2, Plus, Trash2 } from "lucide-react";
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
import { api } from "@/lib/api";
import { errText } from "@/lib/errors";
import { PERMS, usePermission } from "@/lib/perms";
import { useQuartermasters, type QuartermasterEntry } from "@/features/quartermaster/QuartermasterSelect";
import { ConfirmDialog, type ConfirmOptions } from "@/features/clusters/ConfirmDialog";

const USER_KINDS = ["ssh-password", "ssh-private-key", "generic-secret", "api-token"] as const;

/** datetime-local value for an RFC3339 timestamp ("" when unset). */
function dateTimeLocal(iso: string | undefined): string {
  if (!iso) return "";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "";
  const p = (n: number) => String(n).padStart(2, "0");
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
}

/** Whole days from now until iso (negative = in the past). */
function daysUntil(iso: string): number {
  return Math.ceil((new Date(iso).getTime() - Date.now()) / 86_400_000);
}

function daysSince(iso: string | undefined): number {
  if (!iso) return Number.POSITIVE_INFINITY;
  return Math.floor((Date.now() - new Date(iso).getTime()) / 86_400_000);
}

/**
 * Quartermaster view (top-level nav): HarborMaster's encrypted credential
 * vault. Secrets are write-only (create/rotate send the value; it can never
 * be read back). Expiry/rotation hints and the places a credential is
 * referenced are shown per entry; system records are listed for visibility
 * but cannot be rotated or deleted here.
 */
export function QuartermasterView() {
  const { t } = useT();
  const queryClient = useQueryClient();
  const canRead = usePermission(PERMS.quartermasterRead);
  const canWrite = usePermission(PERMS.quartermasterWrite);
  const [name, setName] = useState("");
  const [kind, setKind] = useState<string>("ssh-password");
  const [secret, setSecret] = useState("");
  const [confirm, setConfirm] = useState<ConfirmOptions | null>(null);

  const query = useQuartermasters();
  const credentials = query.data ?? [];

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ["quartermasters"] });
  };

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
    onError: (err) => toast.error(errText(err)),
  });

  const deleteMutation = useMutation({
    mutationFn: async (id: string) => api.del(`/api/quartermasters/${encodeURIComponent(id)}`),
    onSuccess: () => {
      toast.success(t("quartermaster.deleted"));
      invalidate();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const askDelete = (cred: QuartermasterEntry) =>
    setConfirm({
      title: t("quartermaster.delete"),
      message: t("quartermaster.delete.confirm", { name: cred.name }),
      confirmText: t("quartermaster.delete"),
      variant: "danger",
      onConfirm: () => {
        setConfirm(null);
        deleteMutation.mutate(cred.id);
      },
    });

  if (!canRead) {
    return (
      <main className="mx-auto w-full max-w-[1600px] px-4 py-6">
        <p className="text-sm text-muted-foreground">{t("quartermaster.read.required")}</p>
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
      <div className="mb-4 flex flex-wrap items-end justify-between gap-2">
        <div>
          <h1 className="text-lg font-semibold">{t("quartermaster.title")}</h1>
          <p className="mt-1 max-w-3xl text-sm text-muted-foreground">
            {t("quartermaster.description")}
          </p>
        </div>
        <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] font-semibold uppercase">
          {t("quartermaster.entries", { count: credentials.length })}
        </span>
      </div>

      <div className="grid items-start gap-4 lg:grid-cols-[360px_minmax(0,1fr)]">
        <section className="rounded-xl border bg-card p-4 lg:sticky lg:top-4">
          <h2 className="mb-3 flex items-center gap-2 text-sm font-semibold">
            <Plus className="h-4 w-4" />
            {t("quartermaster.create")}
          </h2>
          <div className="grid gap-3">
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
            <div className="grid gap-1.5">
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
            <Button
              className="justify-self-end"
              disabled={!canWrite || !name.trim() || !secret || createMutation.isPending}
              onClick={() => createMutation.mutate()}
            >
              {t("quartermaster.create")}
            </Button>
          </div>
        </section>

        <section className="grid gap-3">
          {query.isPending ? (
            <p className="text-sm text-muted-foreground">{t("common.loading")}</p>
          ) : credentials.length === 0 ? (
            <div className="grid justify-items-center gap-3 rounded-xl border border-dashed px-4 py-10 text-center">
              <span className="flex h-12 w-12 items-center justify-center rounded-full bg-accent">
                <KeyRound className="h-5 w-5 text-muted-foreground" />
              </span>
              <p className="max-w-md text-sm text-muted-foreground">{t("quartermaster.empty")}</p>
            </div>
          ) : (
            credentials.map((cred) => (
              <CredentialRow
                key={cred.id}
                cred={cred}
                canWrite={canWrite}
                kindLabel={kindLabel}
                onDelete={() => askDelete(cred)}
                onChanged={invalidate}
              />
            ))
          )}
        </section>
      </div>

      <ConfirmDialog options={confirm} onCancel={() => setConfirm(null)} />
    </main>
  );
}

/** One vault entry: metadata, expiry/rotation hints, references and actions. */
function CredentialRow({
  cred,
  canWrite,
  kindLabel,
  onDelete,
  onChanged,
}: {
  cred: QuartermasterEntry;
  canWrite: boolean;
  kindLabel: (kind: string) => string;
  onDelete: () => void;
  onChanged: () => void;
}) {
  const { t } = useT();
  const [rotateSecret, setRotateSecret] = useState("");
  const [expires, setExpires] = useState(() => dateTimeLocal(cred.expiresAt));
  const [rotateDays, setRotateDays] = useState(() => String(cred.rotateAfterDays ?? 0));
  const [showRefs, setShowRefs] = useState(false);

  const rotateMutation = useMutation({
    mutationFn: async () =>
      api.post(`/api/quartermasters/${encodeURIComponent(cred.id)}/rotate`, { secret: rotateSecret }),
    onSuccess: () => {
      toast.success(t("quartermaster.rotated"));
      setRotateSecret("");
      onChanged();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const metadataMutation = useMutation({
    mutationFn: async () =>
      api.put(`/api/quartermasters/${encodeURIComponent(cred.id)}/metadata`, {
        expiresAt: expires ? new Date(expires).toISOString() : "",
        rotateAfterDays: Number(rotateDays) || 0,
      }),
    onSuccess: () => {
      toast.success(t("quartermaster.metadata.saved"));
      onChanged();
    },
    onError: (err) => toast.error(errText(err)),
  });

  const refsQuery = useQuery<{ references?: string[] }>({
    queryKey: ["quartermaster-references", cred.id],
    queryFn: () =>
      api.get<{ references?: string[] }>(`/api/quartermasters/${encodeURIComponent(cred.id)}/references`),
    enabled: showRefs,
    retry: false,
  });

  const expiryDays = cred.expiresAt ? daysUntil(cred.expiresAt) : null;
  const rotationDue =
    (cred.rotateAfterDays ?? 0) > 0 && daysSince(cred.updatedAt) >= (cred.rotateAfterDays ?? 0);
  const references = refsQuery.data?.references ?? [];

  return (
    <div className="rounded-xl border bg-card p-4">
      <div className="flex items-start gap-3">
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border border-border bg-muted">
          <KeyRound className="h-5 w-5" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="truncate text-sm font-bold">{cred.name}</span>
            <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] font-semibold uppercase">
              {kindLabel(cred.kind)}
            </span>
            {cred.system ? (
              <span className="rounded-full border px-2 py-0.5 text-[11px] font-semibold text-muted-foreground uppercase">
                {t("quartermaster.system")}
              </span>
            ) : null}
          </div>
          <div className="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-[11px] text-muted-foreground">
            <span>
              {t("quartermaster.updated")} {cred.updatedAt?.slice(0, 10) || "—"}
            </span>
            {cred.lastUsedAt ? (
              <span>
                {t("quartermaster.last.used")} {cred.lastUsedAt.slice(0, 10)}
              </span>
            ) : null}
          </div>
          {cred.expiresAt || (cred.rotateAfterDays ?? 0) > 0 ? (
            <div className="mt-1.5 flex flex-wrap gap-1.5">
              {cred.expiresAt ? (
                <span
                  className={`rounded-full px-2 py-0.5 text-[11px] font-semibold uppercase ${
                    expiryDays !== null && expiryDays < 0
                      ? "bg-destructive/10 text-destructive"
                      : expiryDays !== null && expiryDays <= 14
                        ? "bg-[var(--warn)]/15 text-[var(--warn)]"
                        : "bg-muted"
                  }`}
                >
                  {expiryDays !== null && expiryDays < 0
                    ? t("quartermaster.expired")
                    : t("quartermaster.expires.in.days", { days: expiryDays ?? 0 })}
                </span>
              ) : null}
              {(cred.rotateAfterDays ?? 0) > 0 ? (
                <span
                  className={`rounded-full px-2 py-0.5 text-[11px] font-semibold uppercase ${
                    rotationDue ? "bg-[var(--warn)]/15 text-[var(--warn)]" : "bg-muted"
                  }`}
                >
                  {rotationDue
                    ? t("quartermaster.rotation.due")
                    : t("quartermaster.rotate.after.days", { days: cred.rotateAfterDays ?? 0 })}
                </span>
              ) : null}
            </div>
          ) : null}
        </div>
      </div>

      {!cred.system && canWrite ? (
        <div className="mt-3 grid gap-3 rounded-lg border bg-muted/20 p-3">
          <div className="grid items-end gap-2 sm:grid-cols-[minmax(0,1fr)_auto]">
            <div className="grid gap-1">
              <Label className="text-xs">{t("quartermaster.secret")}</Label>
              <Input
                type="password"
                autoComplete="new-password"
                placeholder="••••••••"
                value={rotateSecret}
                aria-label={t("quartermaster.secret")}
                onChange={(e) => setRotateSecret(e.target.value)}
              />
            </div>
            <Button
              type="button"
              variant="outline"
              disabled={!rotateSecret || rotateMutation.isPending}
              onClick={() => rotateMutation.mutate()}
            >
              {t("quartermaster.rotate")}
            </Button>
          </div>
          <div className="grid items-end gap-2 sm:grid-cols-[minmax(0,1fr)_120px_auto]">
            <div className="grid gap-1">
              <Label className="text-xs">{t("quartermaster.expires")}</Label>
              <Input
                type="datetime-local"
                value={expires}
                aria-label={t("quartermaster.expires")}
                onChange={(e) => setExpires(e.target.value)}
              />
            </div>
            <div className="grid gap-1">
              <Label className="text-xs">{t("quartermaster.metadata.rotate.after")}</Label>
              <Input
                inputMode="numeric"
                value={rotateDays}
                aria-label={t("quartermaster.metadata.rotate.after")}
                onChange={(e) => setRotateDays(e.target.value)}
              />
            </div>
            <Button
              type="button"
              variant="outline"
              disabled={metadataMutation.isPending}
              onClick={() => metadataMutation.mutate()}
            >
              {t("quartermaster.metadata.save")}
            </Button>
          </div>
          <div className="flex flex-wrap items-center gap-2 border-t pt-2">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="gap-1"
              onClick={() => setShowRefs((v) => !v)}
            >
              <Link2 className="h-3.5 w-3.5" />
              {showRefs ? t("quartermaster.references.hide") : t("quartermaster.references.show")}
            </Button>
            <Button
              type="button"
              variant="destructive"
              size="sm"
              className="ml-auto"
              onClick={onDelete}
            >
              <Trash2 className="mr-1 h-3.5 w-3.5" />
              {t("quartermaster.delete")}
            </Button>
          </div>
          {showRefs ? (
            <div className="rounded-md border bg-background p-2 text-xs">
              {refsQuery.isPending ? (
                <span className="text-muted-foreground">{t("common.loading")}</span>
              ) : refsQuery.isError ? (
                <span className="text-destructive">{errText(refsQuery.error)}</span>
              ) : references.length === 0 ? (
                <span className="text-muted-foreground">{t("quartermaster.references.none")}</span>
              ) : (
                <ul className="grid gap-0.5">
                  {references.map((ref) => (
                    <li key={ref} className="flex items-center gap-1.5">
                      <Link2 className="h-3 w-3 shrink-0 text-muted-foreground" />
                      {ref}
                    </li>
                  ))}
                </ul>
              )}
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
