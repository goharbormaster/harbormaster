#!/usr/bin/env bash
# Thin wrapper: the real implementation is the Go tool (single source of
# truth shared with build_plugins.ps1).
set -euo pipefail
cd "$(dirname "$0")/.."
exec go run ./cmd/tools/buildplugins "$@"
