#!/usr/bin/env bash
# Render the canonical shared-file templates into a target plugin checkout.
# Required env: SYNC_TEMPLATES_DIR, TARGET_DIR, LABEL, SHORT, CHECKOUT_DIR,
# EXT, ASSET_PREFIX, KIND, KIND_CAP (see cross-repo-sync.yml matrix).
set -euo pipefail

: "${SYNC_TEMPLATES_DIR:?}"
: "${TARGET_DIR:?}"
: "${LABEL:?}"
: "${SHORT:?}"
: "${CHECKOUT_DIR:?}"
: "${EXT:?}"
: "${ASSET_PREFIX:?}"
: "${KIND:?}"
: "${KIND_CAP:?}"

render() {
  local tmpl="$1" dest="$2"
  mkdir -p "$(dirname "$TARGET_DIR/$dest")"
  sed \
    -e "s|<<LABEL>>|$LABEL|g" \
    -e "s|<<SHORT>>|$SHORT|g" \
    -e "s|<<CHECKOUT_DIR>>|$CHECKOUT_DIR|g" \
    -e "s|<<EXT>>|$EXT|g" \
    -e "s|<<ASSET_PREFIX>>|$ASSET_PREFIX|g" \
    -e "s|<<KIND_CAP>>|$KIND_CAP|g" \
    -e "s|<<kind>>|$KIND|g" \
    "$SYNC_TEMPLATES_DIR/$tmpl" > "$TARGET_DIR/$dest"
  echo "rendered $dest"
}

render "workflows/ci.yml.tmpl" ".github/workflows/ci.yml"
render "workflows/release.yml.tmpl" ".github/workflows/release.yml"
render "workflows/dependabot-auto-merge.yml.tmpl" ".github/workflows/dependabot-auto-merge.yml"
render "workflows/first-interaction.yml.tmpl" ".github/workflows/first-interaction.yml"
render "workflows/labeler.yml.tmpl" ".github/workflows/labeler.yml"
render "workflows/stale.yml.tmpl" ".github/workflows/stale.yml"
render "dependabot.yml.tmpl" ".github/dependabot.yml"
render "CODEOWNERS.tmpl" ".github/CODEOWNERS"
render "pull_request_template.md.tmpl" ".github/pull_request_template.md"
render "labeler.yml.tmpl" ".github/labeler.yml"
render "LICENSE.tmpl" "LICENSE"
render "ISSUE_TEMPLATE/config.yml.tmpl" ".github/ISSUE_TEMPLATE/config.yml"

# Fail loudly if any placeholder survived rendering.
for ph in '<<LABEL>>' '<<SHORT>>' '<<CHECKOUT_DIR>>' '<<EXT>>' '<<ASSET_PREFIX>>' '<<KIND_CAP>>' '<<kind>>'; do
  if grep -R -F -q -- "$ph" "$TARGET_DIR/.github" "$TARGET_DIR/LICENSE"; then
    echo "error: unrendered placeholder $ph remains" >&2
    exit 1
  fi
done
echo "all placeholders rendered"
