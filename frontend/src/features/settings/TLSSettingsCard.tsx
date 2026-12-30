import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { ShieldCheck, Save, Upload } from "lucide-react";
import { api } from "@/lib/api";
import { useT } from "@/i18n";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { PERMS, usePermission } from "@/lib/perms";

/** PEM cert/key files are a few KB; refuse anything huge before reading. */
const MAX_PEM_BYTES = 1024 * 1024;

/** Mirrors the backend tlsInfoResponse (internal/backend/tls.go). */
interface TLSInfo {
  enabled: boolean;
  certFile?: string;
  keyFile?: string;
  subject?: string;
  issuer?: string;
  notBefore?: string;
  notAfter?: string;
  dnsNames?: string[];
  expired?: boolean;
  expiresInDays?: number;
  warnDays: number;
  criticalDays: number;
  severity: string;
  error?: string;
  pendingRestart?: boolean;
}

function expiryTone(severity: string): string {
  switch (severity) {
    case "expired":
    case "critical":
      return "text-[var(--danger)]";
    case "warning":
      return "text-[var(--warn)]";
    case "ok":
      return "text-[var(--success)]";
    default:
      return "text-muted-foreground";
  }
}

/**
 * TLS card (Settings → Server & Logging): served certificate, expiry
 * status at the admin-configured thresholds, and import of a new pair.
 * The certificate applies on the next server start.
 */
export function TLSSettingsCard() {
  const { t } = useT();
  const queryClient = useQueryClient();
  const canWrite = usePermission(PERMS.settingsWrite);
  const [warnDays, setWarnDays] = useState("30");
  const [criticalDays, setCriticalDays] = useState("14");
  const [certPEM, setCertPEM] = useState("");
  const [keyPEM, setKeyPEM] = useState("");
  const [certName, setCertName] = useState("");
  const [keyName, setKeyName] = useState("");

  const infoQuery = useQuery<TLSInfo>({
    queryKey: ["settings-tls"],
    queryFn: () => api.get<TLSInfo>("/api/settings/tls"),
  });
  const info = infoQuery.data;

  const [prevInfo, setPrevInfo] = useState(info);
  if (info !== prevInfo) {
    setPrevInfo(info);
    if (info) {
      setWarnDays(String(info.warnDays || 30));
      setCriticalDays(String(info.criticalDays || 14));
    }
  }

  const save = useMutation({
    mutationFn: (body: Record<string, unknown>) => api.put<TLSInfo>("/api/settings/tls", body),
    onSuccess: (next) => {
      queryClient.setQueryData(["settings-tls"], next);
      toast.success(t("settings.tls.saved"));
    },
    onError: (err) => toast.error(err instanceof Error ? err.message : String(err)),
  });

  const readFile = async (file: File | undefined, setText: (v: string) => void, setName: (v: string) => void) => {
    if (!file) return;
    if (file.size > MAX_PEM_BYTES) {
      toast.error(t("settings.tls.file.too.large"));
      return;
    }
    setText(await file.text());
    setName(file.name);
  };
  // Typed values are clamped to sane thresholds (critical <= warn).
  const warnNum = Math.max(1, Number(warnDays) || 0);
  const criticalNum = Math.min(warnNum, Math.max(1, Number(criticalDays) || 0));

  return (
    <div className="rounded-lg border p-3">
      <div className="mb-1 flex items-center gap-2 text-sm font-semibold">
        <ShieldCheck className="h-4 w-4" />
        {t("settings.tls.title")}
      </div>

      {infoQuery.isPending ? (
        <p className="text-sm text-muted-foreground">…</p>
      ) : !info?.enabled ? (
        <p className="text-sm text-muted-foreground">{t("settings.tls.off")}</p>
      ) : (
        <div className="grid gap-1 text-sm">
          <div className="flex flex-wrap items-center gap-2">
            <span className={`font-semibold ${expiryTone(info.severity)}`}>
              {info.expired
                ? t("settings.tls.expired")
                : t("settings.tls.days.left", { count: info.expiresInDays ?? 0 })}
            </span>
            {info.pendingRestart ? (
              <span className="rounded-full bg-muted px-2 py-0.5 text-[11px] text-muted-foreground">
                {t("settings.tls.pending.restart")}
              </span>
            ) : null}
          </div>
          <div className="text-muted-foreground">
            {t("settings.tls.subject")}: {info.subject}
          </div>
          <div className="text-muted-foreground">
            {t("settings.tls.issuer")}: {info.issuer}
          </div>
          <div className="text-muted-foreground">
            {t("settings.tls.expires")}:{" "}
            {info.notAfter ? new Date(info.notAfter).toLocaleString() : "—"}
          </div>
          {info.error ? <p className="text-xs text-destructive">{info.error}</p> : null}
        </div>
      )}

      <div className="mt-4 grid gap-3 sm:grid-cols-2">
        <div className="grid gap-1.5">
          <Label>{t("settings.tls.warn.days")}</Label>
          <Input
            type="number"
            min={1}
            value={warnDays}
            aria-label={t("settings.tls.warn.days")}
            onChange={(e) => setWarnDays(e.target.value)}
          />
        </div>
        <div className="grid gap-1.5">
          <Label>{t("settings.tls.critical.days")}</Label>
          <Input
            type="number"
            min={1}
            value={criticalDays}
            aria-label={t("settings.tls.critical.days")}
            onChange={(e) => setCriticalDays(e.target.value)}
          />
        </div>
      </div>
      <p className="mt-2 text-xs text-muted-foreground">{t("settings.tls.thresholds.hint")}</p>
      <Button
        className="mt-2"
        size="sm"
        variant="outline"
        disabled={!canWrite || save.isPending}
        onClick={() =>
          save.mutate({ warnDays: warnNum, criticalDays: criticalNum })
        }
      ><Save />
        {t("settings.tls.save.thresholds")}
      </Button>

      <div className="mt-4 grid gap-2 border-t pt-3">
        <Label htmlFor="tls-cert-file">{t("settings.tls.cert.file")}</Label>
        <Input
          id="tls-cert-file"
          type="file"
          accept=".pem,.crt,.cer"
          aria-label={t("settings.tls.cert.file")}
          onChange={(e) => void readFile(e.target.files?.[0], setCertPEM, setCertName)}
        />
        <Label htmlFor="tls-key-file">{t("settings.tls.key.file")}</Label>
        <Input
          id="tls-key-file"
          type="file"
          accept=".pem,.key"
          aria-label={t("settings.tls.key.file")}
          onChange={(e) => void readFile(e.target.files?.[0], setKeyPEM, setKeyName)}
        />
        <div className="flex flex-wrap items-center gap-2">
          <Button
            size="sm"
            disabled={!canWrite || save.isPending || !certPEM.trim() || !keyPEM.trim()}
            onClick={() => save.mutate({ cert: certPEM, key: keyPEM })}
          ><Upload />
            {t("settings.tls.import")}
          </Button>
          {certName || keyName ? (
            <span className="text-xs text-muted-foreground">
              {certName} {keyName}
            </span>
          ) : null}
        </div>
        <p className="text-xs text-muted-foreground">{t("settings.tls.import.hint")}</p>
      </div>
    </div>
  );
}
