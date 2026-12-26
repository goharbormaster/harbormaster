#!/usr/bin/env bash
# Builds the distributable packages from the release binaries in dist/:
# Linux .deb/.rpm/.apk (nfpm), the Homebrew formula and the winget
# manifests (zipped). Used by the release workflow and validated by CI.
#
# Requires: envsubst, zip, nfpm on PATH
#   go install github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.49.2
set -euo pipefail

VERSION=${1:?usage: build-packages.sh <version> [dist-dir]}
DIST=${2:-dist}
ROOT=$(cd "$(dirname "$0")/../.." && pwd)
cd "$ROOT"

NFPM=${NFPM:-nfpm}
command -v envsubst >/dev/null || { echo "envsubst (gettext) is required" >&2; exit 1; }
command -v zip >/dev/null || { echo "zip is required" >&2; exit 1; }
command -v "$NFPM" >/dev/null || { echo "nfpm not found on PATH" >&2; exit 1; }

# deb/rpm/apk versions cannot carry a pre-release "-": RCs ship binaries only.
case "$VERSION" in
  *-*) echo "pre-release $VERSION: skipping packages" >&2; exit 0 ;;
esac

for os in linux darwin windows; do
  for arch in amd64 arm64; do
    ext=""
    [ "$os" = windows ] && ext=".exe"
    f="$DIST/harbormaster-$os-$arch$ext"
    [ -f "$f" ] || { echo "missing $f (build the release binaries first)" >&2; exit 1; }
  done
done

sha() { sha256sum "$1" | cut -d' ' -f1; }
sha_upper() { sha "$1" | tr '[:lower:]' '[:upper:]'; }

# --- Linux packages ---------------------------------------------------
for arch in amd64 arm64; do
  # Rendered next to the repo root: nfpm resolves the relative src paths
  # (dist/, apps/, bundles/, deploy/) from there.
  ARCH=$arch VERSION=$VERSION envsubst < deploy/packages/nfpm.yaml > "nfpm-$arch.yaml"
  for packager in deb rpm apk; do
    "$NFPM" package --config "nfpm-$arch.yaml" --packager "$packager" --target "$DIST"
  done
  rm -f "nfpm-$arch.yaml"
done

# --- Homebrew formula -------------------------------------------------
export VERSION
export SHA256_DARWIN_AMD64=$(sha "$DIST/harbormaster-darwin-amd64")
export SHA256_DARWIN_ARM64=$(sha "$DIST/harbormaster-darwin-arm64")
export SHA256_LINUX_AMD64=$(sha "$DIST/harbormaster-linux-amd64")
export SHA256_LINUX_ARM64=$(sha "$DIST/harbormaster-linux-arm64")
envsubst < deploy/packages/harbormaster.rb.tmpl > "$DIST/harbormaster.rb"

# --- winget manifests -------------------------------------------------
export SHA256_WINDOWS_AMD64=$(sha_upper "$DIST/harbormaster-windows-amd64.exe")
export SHA256_WINDOWS_ARM64=$(sha_upper "$DIST/harbormaster-windows-arm64.exe")
WINGET_DIR="$DIST/winget"
rm -rf "$WINGET_DIR"
mkdir -p "$WINGET_DIR"
envsubst < deploy/packages/winget/version.yaml.tmpl \
  > "$WINGET_DIR/goharbormaster.HarborMaster.yaml"
envsubst < deploy/packages/winget/installer.yaml.tmpl \
  > "$WINGET_DIR/goharbormaster.HarborMaster.installer.yaml"
envsubst < deploy/packages/winget/locale.yaml.tmpl \
  > "$WINGET_DIR/goharbormaster.HarborMaster.locale.en-US.yaml"
(cd "$WINGET_DIR" && zip -q "../harbormaster-winget.zip" ./*.yaml)
rm -rf "$WINGET_DIR"

ls -l "$DIST"
