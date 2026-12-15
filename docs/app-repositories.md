# App repositories

Besides the built-in catalog (`apps/builtin`) and apps uploaded
through the UI, HarborMaster can catalog apps from **external
repositories** configured in **Settings → Apps → App
repositories** (multiple allowed):

| Field | Meaning |
|---|---|
| Name (optional) | Display/cache name; derived from the source when blank |
| Source | Git URL (`https://…`, `ssh://…`, …) **or** a local directory (absolute path, `file://…`, or `./`/`../` relative path) |
| Path | Subdirectory inside the source that contains apps (each app a directory with `app.yaml`, same shape as builtin apps); empty = source root |
| Branch (optional) | Git branch to check out (git sources only) |

Settings validation (`ValidateAppRepositories`, applied before a settings save persists) requires: a non-empty `source`; a relative `path` that cannot escape the source; a plain-ref `branch` (`^[A-Za-z0-9][A-Za-z0-9._/-]*$`); and unique effective names (case-insensitive).

## Sync

- Git sources are cloned (shallow, `--depth 1`) into
  `<data-dir>/app-repos/<slug>-<hash8>` on first sync, where `<slug>`
  is the lowercased effective name with non-alphanumerics replaced by
  `-`, and `<hash8>` is the first 8 hex chars of
  `sha256(source || 0x00 || name)`. Later syncs update the clone in
  place (`remote set-url` + `fetch --prune`, then checkout/reset to
  the configured branch, or `origin/HEAD` with a fast-forward pull
  fallback); a cache directory without `.git` is discarded and
  re-cloned. The `git` executable must be available (it is in the
  Docker image); each repository sync has a 5-minute timeout.
- Local directory sources are read in place — no copy is made; sync
  validates the apps path exists and counts its apps.
- Sync runs at server startup (async, when repositories are
  configured) and on demand via **Sync repositories** in
  Settings → Apps or `POST /api/apps/repositories/sync`
  (`apps:catalog` permission). Per-repo state (pending/ok/error, app
  count, last synced, last error) is shown in Settings → Apps and at
  `GET /api/apps/repositories/status`. Sync uses the currently
  applied configuration — save the settings first; unsaved edits are
  not included (a settings save itself does not trigger a sync).
- After a sync the catalog cache is invalidated and refreshes
  immediately.

## Catalog treatment

Repository apps appear in the catalog (global Apps view and every
cluster's Apps tab) marked **Remote** with the repository name,
are installable like any other app, and are **read-only**: they
cannot be deleted through the UI/API (remove the repository or
fix it upstream instead). In the catalog API they carry
`Source="repo:<effective-name>"` (empty for builtin/custom apps).
Dedupe is by app ID in scan order — builtin apps first, then
custom uploads, then repositories in configured order — so a
built-in or uploaded custom app wins over a repository app with
the same ID, and an earlier repository wins over a later one.

Configuration lives in `settings.json` under `appRepositories`
(or env `HARBORMASTER_APP_REPOSITORIES_JSON`, a JSON array of the
same entries — invalid JSON is ignored — see
[settings.md](settings.md)).
