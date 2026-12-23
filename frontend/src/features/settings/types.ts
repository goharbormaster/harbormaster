/** Pluto/Trivy binary status and download progress (Settings → Pluto/Trivy). */

export interface BinaryStatus {
  available?: boolean;
  version?: string;
  source?: string;
  path?: string;
}

export interface DownloadProgress {
  active?: boolean;
  downloaded?: number;
  total?: number;
}
