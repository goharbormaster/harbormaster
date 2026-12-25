#!/usr/bin/env bash
# Build release-notes.md from changelogs/<tag>.md for the release workflows.
# Shared by release.yml and release-rc.yml so the two cannot drift.
#
# Usage: release-notes.sh <tag> [--prerelease] [--allow-base] [--codename]
#   --prerelease  prepend the RC banner (and mark the release pre-release)
#   --allow-base  fall back to the base X.Y.Z changelog when the exact one is missing
#   --codename    use the changelog heading as the title for x.0.0 releases
#
# Writes release-notes.md and, when GITHUB_OUTPUT is set, name=<title>.
set -euo pipefail

tag="${1#v}"
shift || true
prerelease=false allow_base=false codename=false
for arg in "$@"; do
  case "$arg" in
    --prerelease) prerelease=true ;;
    --allow-base) allow_base=true ;;
    --codename) codename=true ;;
    *) echo "unknown option: $arg" >&2; exit 2 ;;
  esac
done

base="${tag%%-*}"
notes="changelogs/${tag}.md"
if [ ! -f "$notes" ] && $allow_base; then notes="changelogs/${base}.md"; fi
if [ ! -f "$notes" ]; then
  echo "::error::changelog not found: changelogs/${tag}.md" >&2
  exit 1
fi

# Drop the "# HarborMaster x.y.z" heading and the "**Release date:**" line
# (the release title carries both).
grep -v '^# HarborMaster' "$notes" | grep -v '^\*\*Release date:\*\*' > release-notes.md

# Relative doc paths break in a release body, which has no repository
# context: images point at the tagged raw files, every other relative link
# at the tagged repository tree (the changelog lives in changelogs/, so ../
# is the repo root).
sed -i -E \
  -e "s#\]\(\.\./assets/#](https://raw.githubusercontent.com/${GITHUB_REPOSITORY}/${GITHUB_REF_NAME}/assets/#g" \
  -e "s#\]\(\.\./#](https://github.com/${GITHUB_REPOSITORY}/blob/${GITHUB_REF_NAME}/#g" \
  -e "s#\]\((docs|changelogs|deploy)/#](https://github.com/${GITHUB_REPOSITORY}/blob/${GITHUB_REF_NAME}/\1/#g" \
  -e "s#\]\(([A-Za-z0-9_.-]+\.(md|json|ya?ml|png|gif|svg))\)#](https://github.com/${GITHUB_REPOSITORY}/blob/${GITHUB_REF_NAME}/\1)#g" \
  release-notes.md

if $prerelease; then
  { printf '> **Release candidate** (`%s`) - pre-release build, not the final release.\n\n' "$GITHUB_REF_NAME"; cat release-notes.md; } > merged-notes.md
  mv merged-notes.md release-notes.md
fi

# Release title: only major releases (x.0.0) carry the line's codename,
# taken from the changelog heading ("# HarborMaster x.0.0 - Codename").
name="HarborMaster ${tag}"
if $codename && [[ "$tag" =~ ^[0-9]+\.0\.0$ ]]; then
  heading="$(head -n 1 "$notes" | sed 's/^# //')"
  if [[ "$heading" == *"—"* ]]; then name="$heading"; fi
fi
if [ -n "${GITHUB_OUTPUT:-}" ]; then
  echo "name=$name" >> "$GITHUB_OUTPUT"
else
  echo "$name"
fi
