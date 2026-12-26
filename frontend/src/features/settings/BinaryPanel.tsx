import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Field } from "@/components/Field";
import { useT } from "@/i18n";
import { ToggleRow } from "@/features/settings/fields";
import type { BinaryStatus, DownloadProgress } from "@/features/settings/types";

export function BinaryPanel({
  kind,
  pathValue,
  onPathChange,
  allowDownload,
  onAllowChange,
  status,
  downloading,
  progress,
  onDownload,
}: {
  kind: "pluto" | "trivy";
  pathValue: string;
  onPathChange: (v: string) => void;
  allowDownload: boolean;
  onAllowChange: (v: boolean) => void;
  status: BinaryStatus | null;
  downloading: boolean;
  progress?: DownloadProgress;
  onDownload: () => void;
}) {
  const { t } = useT();
  const isPluto = kind === "pluto";
  // Real percentage when the server reported a Content-Length, else null
  // (the ring falls back to an indeterminate spinner).
  const percent =
    progress && progress.total && progress.total > 0
      ? Math.min(100, Math.round(((progress.downloaded || 0) / progress.total) * 100))
      : null;
  const statusText = status?.available
    ? status.version
      ? isPluto
        ? t("settings.pluto.version.source.path", {
            version: status.version,
            source: status.source || "",
            path: status.path || "",
          })
        : t("settings.trivy.version.source.path", {
            version: status.version,
            source: status.source || "",
            path: status.path || "",
          })
      : isPluto
        ? t("settings.pluto.found.source.path", { source: status.source || "", path: status.path || "" })
        : t("settings.trivy.found.source.path", { source: status.source || "", path: status.path || "" })
    : isPluto
      ? t("settings.no.pluto.binary.found.scans.will")
      : t("settings.no.trivy.binary.found.scans.will");

  return (
    <div>
      <div className="grid gap-3 sm:grid-cols-2">
        <Field
          label={isPluto ? t("settings.pluto.binary.path") : t("settings.trivy.binary.path")}
          hint={
            isPluto
              ? t("settings.explicit.path.to.a.pluto.binary")
              : t("settings.explicit.path.to.a.trivy.binary")
          }
        >
          <Input
            value={pathValue}
            placeholder={t("common.auto.detect.path.then.download.cache")}
            aria-label={isPluto ? t("settings.pluto.binary.path") : t("settings.trivy.binary.path")}
            onChange={(e) => onPathChange(e.target.value)}
          />
        </Field>
        <Field label={isPluto ? t("settings.resolved.pluto.binary") : t("settings.resolved.trivy.binary")} hint={t("settings.binary.resolved.hint")}>
          <p className="py-1.5 text-sm text-muted-foreground">{statusText}</p>
        </Field>
      </div>
      <ToggleRow
        checked={allowDownload}
        title={
          isPluto
            ? t("settings.auto.download.pluto.when.missing")
            : t("settings.auto.download.trivy.when.missing")
        }
        sub={
          isPluto
            ? t("common.downloads.the.latest.fairwinds.pluto.release")
            : t("common.downloads.the.latest.trivy.release.sha")
        }
        onCheckedChange={onAllowChange}
      />
      <div className="mt-3.5 flex items-center gap-2">
        <Button variant="outline" disabled={downloading} onClick={onDownload}>
          {downloading ? (
            <>
              <CircularProgress
                value={percent ?? 0}
                indeterminate={percent === null}
                className="mr-1.5 h-4 w-4"
              />
              {isPluto ? t("settings.downloading.pluto") : t("settings.downloading.trivy")}
              {percent !== null ? ` ${percent}%` : ""}
            </>
          ) : isPluto ? (
            t("settings.download.latest.pluto")
          ) : (
            t("settings.download.latest.trivy")
          )}
        </Button>
        <span className="text-xs text-muted-foreground">
          {isPluto
            ? t("settings.fetches.the.newest.pluto.release.into")
            : t("settings.fetches.the.newest.trivy.release.into")}
        </span>
      </div>
    </div>
  );
}

/** Small circular progress ring shown inside the binary download buttons. */

function CircularProgress({
  value,
  indeterminate,
  className,
}: {
  value: number;
  indeterminate?: boolean;
  className?: string;
}) {
  const radius = 8;
  const circumference = 2 * Math.PI * radius;
  const clamped = Math.max(0, Math.min(100, value));
  return (
    <svg viewBox="0 0 20 20" className={className} aria-hidden="true">
      <circle cx="10" cy="10" r={radius} fill="none" strokeWidth="2.5" className="stroke-muted-foreground/30" />
      {indeterminate ? (
        <circle
          cx="10"
          cy="10"
          r={radius}
          fill="none"
          strokeWidth="2.5"
          strokeLinecap="round"
          strokeDasharray={`${circumference * 0.3} ${circumference}`}
          className="origin-center animate-spin stroke-current"
        />
      ) : (
        <circle
          cx="10"
          cy="10"
          r={radius}
          fill="none"
          strokeWidth="2.5"
          strokeLinecap="round"
          strokeDasharray={`${(circumference * clamped) / 100} ${circumference}`}
          transform="rotate(-90 10 10)"
          className="stroke-current transition-[stroke-dasharray] duration-300"
        />
      )}
    </svg>
  );
}
