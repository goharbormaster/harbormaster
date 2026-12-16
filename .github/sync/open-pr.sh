#!/usr/bin/env bash
# After apply.sh has rendered templates into the target checkout: commit any
# drift on a sync branch and open a PR with the GitHub App token. No drift
# (or an already-open sync PR) means no PR is created.
# Required env: TARGET_DIR, REPO_SLUG, APP_TOKEN. Optional: DRY_RUN,
# APP_SLUG, APP_ID, SOURCE_SHA, RUN_URL, GITHUB_RUN_ID.
set -euo pipefail

: "${TARGET_DIR:?}"
: "${REPO_SLUG:?}"
: "${APP_TOKEN:?}"

cd "$TARGET_DIR"

if [ -z "$(git status --porcelain)" ]; then
  echo "no drift for $REPO_SLUG — nothing to sync"
  exit 0
fi

echo "drift detected for $REPO_SLUG:"
git diff --stat
git status --short

if [ "${DRY_RUN:-false}" = "true" ]; then
  echo "dry run — would open a sync PR with these changes:"
  git diff --name-only
  exit 0
fi

# Avoid duplicate PRs while a previous sync PR is still open/unmerged.
existing_pr="$(GH_TOKEN="$APP_TOKEN" gh pr list \
  --repo "goharbormaster/$REPO_SLUG" --state open --limit 20 \
  --json number,title \
  --jq '[.[] | select(.title == "sync: update shared files from harbormaster")] | first | .number // empty')"
if [ -n "$existing_pr" ]; then
  echo "sync PR #$existing_pr already open for $REPO_SLUG — skipping duplicate"
  exit 0
fi

branch="sync/shared-files-${GITHUB_RUN_ID:-manual}"
git checkout -b "$branch"
git add -A -- .github LICENSE

app_slug="${APP_SLUG:-github-actions}"
app_id="${APP_ID:-41898282}"
git config user.name "${app_slug}[bot]"
git config user.email "${app_id}+${app_slug}[bot]@users.noreply.github.com"
git commit -m "sync: update shared files from harbormaster"
git push origin "$branch"

changed_files="$(git diff --name-only HEAD~1 HEAD | sed 's/^/- /')"
body_file="$(mktemp)"
cat > "$body_file" <<EOF
Automated shared-file sync from [goharbormaster/harbormaster](https://github.com/goharbormaster/harbormaster) at \`${SOURCE_SHA:-main}\`.

Workflow run: ${RUN_URL:-<unknown>}

Canonical templates live in \`.github/sync/templates/\` on \`harbormaster/main\`. Review the diff and merge through the normal ruleset/CI process.

Changed files:
$changed_files
EOF

GH_TOKEN="$APP_TOKEN" gh pr create \
  --repo "goharbormaster/$REPO_SLUG" \
  --base main \
  --head "$branch" \
  --title "sync: update shared files from harbormaster" \
  --body-file "$body_file"
