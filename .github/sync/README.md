# Cross-repo sync

The canonical copies of the files shared by every plugin/template
repository live in `templates/` here. The
[cross-repo-sync workflow](../workflows/cross-repo-sync.yml) renders
them per repository and opens a `sync: update shared files from
harbormaster` PR wherever the rendered result differs from the
target's `main`. No drift → no PR.

**Edit the templates here, never the copies in plugin repos.** Direct
edits in targets will be overwritten by the next sync PR.

## Synced files

| Template | Target path |
|---|---|
| `workflows/ci.yml.tmpl` | `.github/workflows/ci.yml` |
| `workflows/release.yml.tmpl` | `.github/workflows/release.yml` |
| `workflows/dependabot-auto-merge.yml.tmpl` | `.github/workflows/dependabot-auto-merge.yml` |
| `workflows/first-interaction.yml.tmpl` | `.github/workflows/first-interaction.yml` |
| `workflows/labeler.yml.tmpl` | `.github/workflows/labeler.yml` |
| `workflows/stale.yml.tmpl` | `.github/workflows/stale.yml` |
| `dependabot.yml.tmpl` | `.github/dependabot.yml` |
| `CODEOWNERS.tmpl` | `.github/CODEOWNERS` |
| `pull_request_template.md.tmpl` | `.github/pull_request_template.md` |
| `labeler.yml.tmpl` | `.github/labeler.yml` |
| `LICENSE.tmpl` | `LICENSE` |
| `ISSUE_TEMPLATE/config.yml.tmpl` | `.github/ISSUE_TEMPLATE/config.yml` |

Deliberately **not** synced (per-plugin content): plugin code and
tests, `README.md`, changelogs, `CONTRIBUTING.md`, `SECURITY.md`,
`AGENTS.md`, and the `bug_report`/`feature_request` issue templates
(their environment hints are platform-specific).

## Placeholders

Rendered per repository from the workflow matrix (`apply.sh`):

| Placeholder | Meaning | Example |
|---|---|---|
| `<<LABEL>>` | Display label | `EC2 drydock`, `Telegram barrelman` |
| `<<SHORT>>` | Binary base name | `ec2`, `telegram`, `template-drydock` |
| `<<CHECKOUT_DIR>>` | CI checkout dir | `drydock`, `barrelman` |
| `<<EXT>>` | Binary extension | `hdp`, `hbp` |
| `<<ASSET_PREFIX>>` | Release asset prefix | `harbormaster-ec2`, `barrelman-telegram` |
| `<<KIND_CAP>>` / `<<kind>>` | Plugin kind | `Drydock`/`drydock`, `Barrelman`/`barrelman` |

## Adding a new plugin repository

1. Install the `goharbormaster-sync` GitHub App on the new repo
   (org Settings → Integrations → GitHub Apps → `goharbormaster-sync`
   → Configure → add repository).
2. Add a matrix entry (and a `target` dispatch option) in
   `cross-repo-sync.yml` with the repo's values above.
3. Run the workflow manually for that repo with **dry run** first,
   then for real.

## Running manually

Actions → **Cross-repo sync** → Run workflow: pick a target
(or `all`) and optionally **dry run** to report drift without
pushing branches or opening PRs. Scheduled runs (Mondays 09:00 UTC)
sync the whole fleet; an already-open sync PR suppresses duplicates
until it is merged.

## Auth

The workflow mints a short-lived installation token for the
`goharbormaster-sync` GitHub App from the `SYNC_APP_ID` /
`SYNC_APP_PRIVATE_KEY` repository secrets on `harbormaster`. The app
needs Contents + Pull requests + Workflows write on the target
repos; the default `GITHUB_TOKEN` cannot cross repositories.
