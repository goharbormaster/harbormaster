# Thin wrapper: the real implementation is the Go tool (single source of
# truth shared with make_builtin_apps.sh).
param(
    [string]$AppsYaml = "",
    [switch]$Offline,
    [switch]$Check
)
$ErrorActionPreference = "Stop"
$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
$ToolArgs = @()
if (-not [string]::IsNullOrWhiteSpace($AppsYaml)) {
    $ToolArgs += @("-input", $AppsYaml)
}
if ($Offline) { $ToolArgs += "-offline" }
if ($Check) { $ToolArgs += "-check" }
$ToolArgs += $args

Push-Location $RepoRoot
try {
    & go run ./cmd/tools/makebuiltinapps @ToolArgs
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
    Pop-Location
}
