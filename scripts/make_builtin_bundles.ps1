# Thin wrapper: the real implementation is the Go tool (single source of
# truth shared with make_builtin_bundles.sh).
param(
    [string]$BundlesYaml = "",
    [switch]$Check
)
$ErrorActionPreference = "Stop"
$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
$ToolArgs = @()
if (-not [string]::IsNullOrWhiteSpace($BundlesYaml)) {
    $ToolArgs += @("-input", $BundlesYaml)
}
if ($Check) { $ToolArgs += "-check" }
$ToolArgs += $args

Push-Location $RepoRoot
try {
    & go run ./cmd/tools/makebuiltinbundles @ToolArgs
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
    Pop-Location
}
