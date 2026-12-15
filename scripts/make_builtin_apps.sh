#!/usr/bin/env bash
# Thin wrapper: the real implementation is the Go tool (single source of
# truth shared with make_builtin_apps.ps1). Extra args pass through
# (e.g. -offline, -check, -input <file>).
set -euo pipefail
cd "$(dirname "$0")/.."
exec go run ./cmd/tools/makebuiltinapps "$@"
