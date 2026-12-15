# pluto

`github.com/goharbormaster/harbormaster/internal/pluto`

Wrapper around the Fairwinds Pluto CLI, which detects Kubernetes apiVersions that are deprecated or removed in a target version. Resolves the binary from an explicit path, `PATH`, or the download cache; auto-downloads checksum-verified releases when allowed (`HARBORMASTER_PLUTO_NO_DOWNLOAD` is a hard kill-switch).

Package documentation:

```go
Package pluto wraps the Fairwinds Pluto CLI, which finds Kubernetes
resources using deprecated or removed apiVersions. The binary is
resolved from (in order): an explicit path (Options.ExplicitPath —
the Settings UI's Pluto tab, falling back to the
HARBORMASTER_PLUTO_BIN environment variable), PATH, a previously
downloaded copy in the cache directory, or — when
Options.AllowDownload is set — a fresh download of the latest
GitHub release (SHA-256 verified against the release's
checksums.txt before use).
```

## Exported API

**Types:** `Resolved`, `Options`, `APIInfo`, `Finding`

**Constants and variables:** `EnvBinVar`, `EnvNoDownloadVar`, `ErrNotAvailable`

**Functions:** `EnvExplicitPath`, `EnvDownloadDisabled`, `Lookup`, `Ensure`, `DownloadLatest`, `NormalizeTargetVersion`, `ScanHelm`, `ScanAPIResources`, `ScanFiles`

## Notes

- Used by the cluster Update tab to gate in-place Kubernetes upgrades.
