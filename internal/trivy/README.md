# trivy

`github.com/goharbormaster/harbormaster/internal/trivy`

Wrapper around the Aqua Trivy CLI for image vulnerability scanning: resolves the binary (explicit path, `PATH`, or download cache) with SHA-256-verified auto-download (`HARBORMASTER_TRIVY_NO_DOWNLOAD` kill-switch), scans every unique cluster image by digest, and parses reports into severity counts and CVE details for the Vulnerabilities tab.

Package documentation:

```go
Package trivy wraps the Aqua Security Trivy CLI, which scans
container images for known vulnerabilities (CVEs in OS and
language packages). The binary is resolved from (in order): an
explicit path (Options.ExplicitPath — HARBORMASTER_TRIVY_BIN),
PATH, a previously downloaded copy in the cache directory, or —
when Options.AllowDownload is set — a fresh download of the
latest GitHub release (SHA-256 verified against the release's
checksums.txt before use).
```

## Exported API

**Types:** `Vulnerability`, `Counts`, `Resolved`, `Options`

**Constants and variables:** `EnvBinVar`, `EnvNoDownloadVar`, `ErrNotAvailable`

**Functions:** `SeverityRank`, `ParseImageReport`, `ScanImage`, `EnvExplicitPath`, `EnvDownloadDisabled`, `Lookup`, `Ensure`, `DownloadLatest`

**Methods:** `Add`, `CountFor`

## Notes

- The Docker image pins and bundles Trivy; pinning a local binary always wins over downloads.
