# AGENTS.md — working in the HarborMaster repo

Guidance for AI agents (and humans) modifying this codebase. Pair with
[`CONTRIBUTING.md`](CONTRIBUTING.md) (human contributor rules) and
[`INSTALL.md`](INSTALL.md) (deployment). When in doubt, the docs index
is [`docs/README.md`](docs/README.md).

## What this is

HarborMaster (v1.2.0) provisions Kubernetes clusters (kubeadm +
kube-vip + selectable CNI/CRI catalog apps over SSH — containerd is
the builtin CRI, other catalog runtimes install via `installScript`
with `criFields` substituted) on VMs created by pluggable drydock plugins,
then manages apps/lifecycle via Web UI (React, embedded in the Go
binary), REST API, and CLI. Cluster identity is by **ID** (duplicate
names allowed; name resolution 409s when ambiguous).

## Layout

| Path | What |
|---|---|
| `cmd/harbormaster/` | CLI entry (`serve`, `cluster`, `drydock`, `credential`, …) |
| `cmd/tools/makebuiltinapps/` | Generates `apps/builtin/**` from `scripts/apps/apps.yaml` |
| `cmd/tools/makebuiltinbundles/` | Generates `bundles/builtin/**` from `scripts/bundles/bundles.yaml` |
| `cmd/tools/buildplugins/` | Builds drydock plugin binaries |
| `internal/backend/` | HTTP server, routes, handlers (`handlers/` subpackage) |
| `internal/provisioner/` | kubeadm deploy/join/upgrade, guest disk prep (`disks.go`) |
| `internal/drydocks/` | go-plugin loader (dispense + Init + schema cache) |
| `internal/apps/` | App catalog manager: install (helm/manifest/kustomize), values templating, repositories, bundles (`bundle-install` job, structure preview, edit values) |
| `internal/auth/` | RBAC, tokens, managed users/groups, OIDC credential store, cluster JWTs |
| `internal/k8s/` | client-go inspection (nodes, pods, releases), Bilge garbage scan/delete (`garbage.go`: `ScanGarbage`, `DeleteGarbage`) |
| `internal/dns/` | Embedded authoritative DNS server (UDP/TCP forwarding with allow-list, AXFR/TSIG, reverse PTR zones) |
| `internal/quartermaster/` | Encrypted credential vault (`qm:<id>` refs, system records, expiry metadata) |
| `internal/backend/oidc_credentials.go` | Vault-backed OIDC refresh-token custody (legacy `credentials/oidc.json` import) |
| `internal/jobs/` | In-memory job manager (status/logs per cluster) |
| `internal/model/` | Shared types: cluster config, statuses, bare-metal host, plugin SDK mirror |
| `pkg/plugins/` | Plugin SDK contract (`PluginProvider` RPC interface) |
| `internal/barrelmen/` | Alert manager: routing rules, scoped (global/domain/cluster) delivery, templates |
| `internal/storage/` (+ `stores/`) | Unified entity store backend (`storage.OpenBackend`): JSON files or one SQL pool for every entity |
| `internal/settings/` | Persisted settings store (`settings.json` file or `hm_settings` SQL table) |
| `frontend/` | React 19 + TS + Vite + Tailwind v4 + shadcn/ReUI (base-nova); TanStack Query |
| `frontend/packs/<lang>/` | Pluggable i18n packs (`lang.json` + `index.js`); only `en` ships in-tree |
| `frontend/themes/<family>/` | Built-in theme metadata; runtime themes via `<data-dir>/themes/` |
| `scripts/apps/apps.yaml` | **Catalog source of truth** (the `apps/` tree is generated, gitignored) |
| `scripts/bundles/bundles.yaml` | **Bundles source of truth** (the `bundles/` tree is generated, gitignored); new entries start from `scripts/bundle_template.yaml` |
| `scripts/app_template.yaml` | Commented starting point for new catalog entries |
| `src/plugins/drydocks/<name>/` | Drydock plugin sources - **each its own repo, gitignored here** (local checkouts only) |
| `src/plugins/barrelmen/<name>/` | Barrelman plugin sources - **each its own repo, gitignored here** (local checkouts only) |
| *(sibling folders)* | `../goharbormaster.github.io` (project website repo), `../github-rulesets` (branch/tag rulesets per repo), `../drydock-template`, `../barrelmen-template` (starter repos) |
| `deploy/{standalone,systemd,helm}` | Docker Compose / systemd / Helm chart |
| `docs/`, `changelogs/<version>.md` | Documentation; one changelog file per version |

## Build & run

The Go binary **embeds the frontend** — build the UI first or the
server serves a "not built" page:

```bash
cd frontend && npm ci && npm run build && cd ..   # Node 22
go build -trimpath -o harbormaster ./cmd/harbormaster      # from repo root!
go run ./cmd/tools/buildplugins                          # drydock plugins (once)
make apps                                                # generate apps/ catalog (fresh checkout!)
make bundles                                             # generate bundles/ builtin bundles
```

- `go build` **must run from the repo root** (fails from `frontend/`).
- `make` targets: `build`, `run`, `test`, `vet`, `typecheck`, `frontend`, `frontend-dev`, `apps`, `bundles`, `plugins`, `lint` (= vet + fmt-check + typecheck), `fmt-check`, `docker`, `helm-lint`, `helm-template`, `helm-package`, `clean`.
- Dev server pattern:
  `harbormaster serve --addr 127.0.0.1:18081 --data-dir <tmp> --store cluster.json --auth-username admin --auth-password <invented-test-password>`
  (never the operator's real password in a dev copy).
- Stop any running `harbormaster` before rebuilding the exe or the
  plugin binaries (`.hdp`/`.hbp`) — Windows locks both while the server runs.
- Toolchain: Go version from [`go.mod`](go.mod), Node 22.

## Tests

```bash
go test ./...                # unit tests (generate catalog first: make apps)
go vet ./... && gofmt -l .   # statics; race needs gcc/CGO
cd frontend && npm run typecheck
```

`TestBuiltinCatalogValidity` reads the generated `apps/builtin` tree
from disk — after editing `scripts/apps/apps.yaml`, regenerate
(`make apps`) before testing. SQL-store integration tests are behind
`-tags=integration` with `HM_TEST_PG_DSN`/`HM_TEST_MYSQL_DSN` (see
README).

## App catalog workflow

- Edit **`scripts/apps/apps.yaml` only**; never hand-edit `apps/builtin/**`
  (gitignored; regenerated by `go run ./cmd/tools/makebuiltinapps`,
  `-offline` keeps icons, `-check` verifies sync).
- New apps start from [`scripts/app_template.yaml`](scripts/app_template.yaml)
  (fully commented). Manifest format: `docs/apps-structure.md`.
- App `fields` (ConnFieldSchema-shaped) work for **any** type: the
  install dialog renders them; entered values reach the values
  template as `.Fields.<key>` (`quote` helper for YAML-safe secrets).
  A field of type `credential` renders a Quartermaster picker and
  stores the `qm:<id>` reference; values and rendered manifests
  support `{{ Quartermaster.<name-or-id> }}` / `{{ qm:<id> }}`
  templating, resolved server-side at install time and never persisted
  or logged.
  For `oidc` provider apps fields instead drive the create-cluster
  OIDC picker (`issuerUrl`/`clientId` → apiserver flags, extras →
  `providerFields`). `cni`/`lb`/`oidc` are never installable
  (`isProvisioningManagedType` guard in `resolveInstallTarget`).
- Edit **`scripts/bundles/bundles.yaml` only** for bundles; never hand-edit
  `bundles/builtin/**` (gitignored; regenerated by
  `go run ./cmd/tools/makebuiltinbundles`, `-check` verifies sync).
  `extends` ordering is `max(inherited order) + order`; `a|b` entries
  are alternatives.

## Frontend conventions

- Undocumented frontend easter eggs exist (in `App.tsx`, `Logo.tsx`,
  `ConsoleDrawer.tsx`, `index.css`) — leave them alone unless the
  maintainer asks; do not document them in user docs/changelog/README.
- Screenshots (`assets/screenshots/`): **always high-res** — capture
  at native resolution (the in-app automation browser's ~716px viewport
  upscales soft; prefer headless Edge via CDP at 1920×1080 with
  deviceScaleFactor 2, see the `cdp_shots.py` pattern in the temp
  workspace), normalize to PNG width 1920 (login 1600; the header
  strip is cropped from the clusters shot), default-dark theme unless
  the shot is a theme variant; sync copies into the website repo's
  `assets/screenshots/`.
- i18n: English-only bundled UI. **Add new keys to both**
  `frontend/packs/en/index.js` and `frontend/src/i18n/en.ts`.
  `t()` strips leading emoji pictographs; K8s API status strings stay
  English in every language, HarborMaster's own enums localize.
- Themes: legacy palette vars (`--bg`, `--card`, `--success`, …) are
  declared per `[data-theme]` block in `src/index.css`; shadcn tokens
  derive from them (`--color-success`, `--color-destructive`, …).
  Never hardcode status colors — use the tokens. Hover surfaces must
  differ from the background in every family.
- Base UI (ReUI), not Radix: dropdown items use `onClick` (not
  `onSelect`, silently ignored); `DropdownMenuLabel` must sit inside
  `DropdownMenuGroup`. Dialogs: no `backdrop-blur`/zoom (perf);
  keep heavy subtrees memoized so 2s polling doesn't re-render
  open modals.
- Numbers/inputs: themed `NumberInput`, standard input shape; buttons
  get pointer cursor (not-allowed when disabled); scrollbars themed.

## Backend conventions

- Secrets are **write-only over the API**: responses redact SSH
  passwords/keys and credential-looking plugin-config keys
  (`handlers/redact.go` blanks; bare-metal hosts use a `********`
  sentinel). Updates treat empty/sentinel as keep-existing.
  Quartermaster (`internal/quartermaster/vault.go`) stores encrypted
  entries (`quartermaster.json`/`quartermasters` table); `qm:<id>`
  references in plugin configs, settings secrets, webhook secrets and
  app values are resolved server-side at use time and never persisted
  in plaintext. OIDC refresh tokens, per-cluster webhook secrets and
  the webhook signing key are Quartermaster system records (legacy
  `credentials/` files imported once). Deleting an entry still
  referenced is refused (409). The Quartermaster key
  (`HARBORMASTER_QUARTERMASTER_KEY` / `--quartermaster-key[-file]`)
  is required.
- Cluster status: stored status is never mutated by read paths.
  Display status is computed per request into `effectiveStatus`
  (node-readiness degraded logic + running-job mirroring in
  `handlers/clusters.go`); inspect gating uses stored status.
- Jobs run in goroutines with background-derived contexts (page
  navigation doesn't cancel them). Mutating cluster operations go
  through `jobMgr.TryBeginForCluster` (one job per cluster).
- Plugins are go-plugin RPC **executables** named `.hdp` (drydocks) /
  `.hbp` (barrelmen) (not `-buildmode=plugin`); the host degrades
  gracefully when an older plugin binary lacks newer RPCs (schema
  getters return nil). Every plugin repo has a `release` workflow
  (`v*` tag → cross-builds `.hdp`/`.hbp` for 5 platforms +
  `checksums.txt` GitHub Release; asset names
  `<repo>-<os>-<arch>.hdp|.hbp` are what the CLI install selects).
- Domain membership resolution is **strict by user kind** (managed:
  explicit user IDs + `localGroups`; OIDC/LDAP: `groups` only) —
  `resolveDomainMembers` in `handlers/domains.go`. Domain settings
  edit via `PUT /api/domains/{domain}` (pointer fields: omitted =
  unchanged, empty = cleared). Membership grants no permissions.
- Guest scripts are **POSIX sh** (SSH may be dash) and **idempotent**:
  disk prep reclaims already-prepared disks instead of demanding
  unused ones (`internal/provisioner/disks.go`).
- Node autoscaler is **Experimental**, VM-workers only; bare-metal
  hosts are fixed capacity, manual inventory only (managed from a
  cluster's Nodes tab, per-host SSH credentials inside the record).
- Hotkeys do not exist — do not re-add a hotkey feature.

## Git rules (strict)

- **Nothing is pushed unless the user explicitly says so.** (Pushed so
  far at explicit user request: `barrelman-email` and
  `goharbormaster.github.io`.) Drydock and barrelman plugins are not
  tracked in this repo at all (own repositories, gitignored local
  checkouts under `src/plugins/drydocks/` and
  `src/plugins/barrelmen/`); pushing this repo never includes them.
- **Pushes to `main` are without CI; tag pushes are with CI.**
  Commits landing on `main` carry `[skip ci]` in the subject.
  Release/version commits that will be tagged must not carry
  `[skip ci]`, so tag-triggered workflows (core Release/Docker/
  Helm, plugin releases) run.
- Plugin checkouts require the released HarborMaster SDK module
  (no committed local `replace` — Dependabot cannot resolve local
  replaces); its own repo's CI rewrites in a replace to a side
  checkout of this repo (see the plugin's `.github/workflows/ci.yml`).
  For local builds against this repo root, add the replace
  temporarily and leave it uncommitted.
- **All repositories use the SHA-256 object format**
  (`extensions.objectformat=sha256`). Pushing needs sha256-capable
  git. In GitHub Actions, checkout needs `fetch-depth: 0` plus
  `GIT_DEFAULT_OBJECT_FORMAT` **and** `GIT_DEFAULT_HASH` env (and/or
  the pre-checkout `git config --global init.default* sha256` step) —
  otherwise CI fails fetching ('couldn't find remote ref' /
  'mismatched algorithms: client sha1; server sha256'). Rulesets
  (sibling `../github-rulesets` repo) only enforce on public repos
  or a Team org.
- **Never commit** runtime state, all covered by `.gitignore`:
  root `/*.json` (the tracked YAML examples under `examples/`
  are unaffected; so `settings.json`,
  `groups.json`, `jobs.json`, `cluster.json` are ignored;
  `groups.json`/`settings.json` are regenerated by server/tests —
  delete freely, never commit), `/tools/`, `/avatars/`,
  `credentials/`, `/apps/`, `kubeconfigs/*`, `/plugins/` (generated
  plugin binaries + README copies).
- All text files are **LF** (`.gitattributes`: `* text=auto eol=lf`).
  Run `gofmt -w` on touched Go files; `git status` must be clean
  except the user's own artifacts above.
- Changelog: user-visible changes get an entry in
  `changelogs/<current-version>.md` in the **same commit** as the
  code. Keep the three version locations in sync when bumping:
  `internal/cmd/config.go` (`Version`), `deploy/helm/harbormaster/Chart.yaml`
  (`version`+`appVersion`), `frontend/package.json` (`version`).
  Root `CHANGELOG.md` routes to the current file.
- Commit style: Conventional Commits (`feat(scope):`, `fix(scope):`,
  `docs:`, `chore:`) with a body explaining *why*, split by concern
  (backend / catalog / frontend / docs) like the existing history.
- Branching (full model + graphs in [`BRANCHING.md`](BRANCHING.md)):
  trunk-based on `main`. Work lands on short-lived topic branches
  (`feat/`, `fix/`, `ci/`, `docs/`, `chore/` + kebab slug) merged by
  squash PR with CI green; head branches are deleted after merge.
  Direct-to-`main` commits only for docs/changelog-only fixes or
  emergencies. Core only: `release/<major.minor>` branches carry
  patches (fixes cherry-picked from `main`, tagged there); release
  candidates (`vX.Y.Z-rcN`) are tagged on the release branch itself,
  which merges into `main` only at the final release; plugins,
  templates and the site have no release branches (tag from `main`).
  Tags are annotated `vMAJOR.MINOR.PATCH` and immutable — never move
  or delete a tag, fix forward with a patch tag. Multi-repo features
  use the same branch slug in every repo, core merged first.

## Environments

- The operator's live server usually runs via `go run` from the repo
  root on `:8080` (`--data-dir .`) — backend changes need a restart
  there, and its plugin binaries (`.hdp`) are locked while it runs (stop it
  before `buildplugins`). Its local data (`credentials/`,
  `baremetal-hosts.json`, `settings.json`, cluster store) is real
  operator state: never delete or commit it.
- A throwaway dev copy lives outside the repo (temp dir) with an
  invented test password; dev clusters there mirror the operator's
  test cluster. Never print real passwords from any record.
- Ports/flags/env: see [`docs/settings.md`](docs/settings.md);
  modes in [`INSTALL.md`](INSTALL.md).

## Key docs

[`docs/README.md`](docs/README.md) (index) · [`docs/architecture.md`](docs/architecture.md) ·
[`docs/security.md`](docs/security.md) (auth/RBAC/secret handling) ·
[`docs/drydocks.md`](docs/drydocks.md) (plugin SDK) ·
[`docs/apps-structure.md`](docs/apps-structure.md) (catalog manifest) ·
[`docs/oidc-clusters.md`](docs/oidc-clusters.md) (brokered OIDC, apiserver OIDC, webhook auth) ·
[`docs/node-autoscaling.md`](docs/node-autoscaling.md) (Experimental autoscaler + bare-metal) ·
[`docs/networks.md`](docs/networks.md) (address pools, DNS zones/records) ·
[`docs/dns-server.md`](docs/dns-server.md) (embedded DNS, upstreams, TSIG, forwarding) ·
[`docs/quartermaster.md`](docs/quartermaster.md) (credential vault) ·
[`docs/bundles.md`](docs/bundles.md) (app bundles) ·
[`docs/bilge.md`](docs/bilge.md) (garbage collector) ·
[`docs/cli.md`](docs/cli.md) (CLI reference) ·
[`docs/themes.md`](docs/themes.md) · [`docs/translations.md`](docs/translations.md)
