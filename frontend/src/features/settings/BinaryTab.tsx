import { BinaryPanel } from "./BinaryPanel";
import type { BinaryStatus, DownloadProgress } from "./types";

/**
 * Settings → Pluto / Trivy: binary path override, auto-download toggle,
 * resolved status and the download button (one tab per kind).
 */
export function BinaryTab({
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
  onPathChange: (value: string) => void;
  allowDownload: boolean;
  onAllowChange: (value: boolean) => void;
  status: BinaryStatus | null;
  downloading: boolean;
  progress?: DownloadProgress;
  onDownload: () => void;
}) {
  return (
    <BinaryPanel
      kind={kind}
      pathValue={pathValue}
      onPathChange={onPathChange}
      allowDownload={allowDownload}
      onAllowChange={onAllowChange}
      status={status}
      downloading={downloading}
      progress={progress}
      onDownload={onDownload}
    />
  );
}
