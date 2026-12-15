# Thin wrapper: the real implementation is the Go tool (single source of
# truth shared with build_plugins.sh).
$ErrorActionPreference = "Stop"
$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
Push-Location $RepoRoot
try {
    & go run ./cmd/tools/buildplugins @args
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
    Pop-Location
}
