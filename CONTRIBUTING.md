# Contributing to HarborMaster

Development setup, required checks, and project conventions.
Architecture: [docs/architecture.md](docs/architecture.md);
plugins: [docs/drydocks.md](docs/drydocks.md).

## Code of conduct

Be respectful and constructive. Harassment, discrimination, or
disruptive behavior is not welcome in issues, PRs, or reviews.
Maintainers may remove comments or close contributions that violate
this, at their discretion.

By contributing you agree that your changes are licensed under the
[Apache License 2.0](LICENSE), with no additional terms unless you
state otherwise in the pull request.

## Development setup

Requirements:

- **Go** (version from `go.mod`)
- **Node.js 22 LTS** + npm (the frontend is built with Vite and
  embedded into the binary — there is no zero-build mode anymore)
- `make` (optional; every target below shows the underlying command)

```bash
git clone --recurse-submodules https://github.com/goharbormaster/harbormaster.git
cd harbormaster
# The catalog/bundle sources are submodules (scripts/apps, scripts/bundles);
# an existing clone updates them with: git submodule update --init
# Drydock plugins live in their own repositories; to build one locally,
# clone it into src/plugins/drydocks/<name>/ (gitignored here).

make apps            # generate apps/builtin from scripts/apps/apps.yaml (required on a fresh checkout; tests read it from disk)
make bundles         # generate bundles/builtin from scripts/bundles/bundles.yaml
make frontend        # npm ci + npm run build in frontend/
make plugins         # build drydock plugin binaries into plugins/
make build           # frontend + plugins + Go binary (./harbormaster)
make run             # build everything, then serve on 127.0.0.1:8080
```

Without credentials the server only binds loopback. For authenticated
development:

```bash
HARBORMASTER_AUTH_USERNAME=admin HARBORMASTER_AUTH_PASSWORD=dev \
  ./harbormaster serve --addr 127.0.0.1:8080
```

Frontend development with HMR: run the server as above, then
`make frontend-dev` (Vite on :5173, proxying `/api` to :8080).

## Checks

Run these before opening a PR (CI runs the same):

```bash
make apps            # once on a fresh checkout (see above)
make vet             # go vet ./...
make test            # go test ./... (race in CI)
make typecheck       # tsc --noEmit in frontend/
make frontend        # production frontend build must succeed
gofmt -l .           # must print nothing
```

The SQL store integration tests are build-tagged and need live
PostgreSQL/MySQL (`go test -tags=integration ./internal/storage/stores/ -run Integration -v -count=1`,
with `HM_TEST_PG_DSN` / `HM_TEST_MYSQL_DSN`, as in `.github/workflows/ci-go.yml`).

## Making changes

1. **Issues first for anything substantial** — use the bug report /
   feature request templates; discuss design before writing lots of
   code.
2. **Branch from `main`**, keep PRs focused (one concern per PR).
3. **Go**: follow existing package layout (`internal/`, `pkg/`,
   `cmd/`); new user-visible behavior needs tests. Handlers live in
   `internal/backend/` (auth/settings) or
   `internal/backend/handlers/` (clusters/apps/jobs, networks/DNS,
   Bilge `/garbage`, bundles, Quartermaster); routes are registered in
   `internal/backend/routes.go` and bundles are served by
   `GET/POST /api/bundles`; keep the `{error: "..."}` JSON error shape.
4. **Frontend** (`frontend/`): React 19 + TypeScript strict +
   Tailwind v4 + shadcn/ReUI components (`components.json` style
   `base-nova`, Base UI — not Radix). Add components with the
   shadcn CLI (`npx shadcn@latest add <component>`, ReUI registry
   in `components.json`) over hand-rolling primitives; do not
   introduce Radix primitives. API types mirror `internal/api`
   DTOs — when the backend shape changes, update `src/lib/` types
   in the same PR.
5. **i18n**: UI strings are key-based. Add the key to the English
   pack (`frontend/packs/en/index.js` **and** the bundled
   static copy `frontend/src/i18n/en.ts`); community packs are
   folders under `frontend/packs/<lang>/` (see
   [docs/translations.md](docs/translations.md)). Kubernetes API
   status values stay English-only by design. Note the React `t()`
   strips leading emoji pictographs — use Lucide icons in
   components, not emoji prefixes in pack values.
6. **Themes**: built-in palettes are token blocks in
   `frontend/src/index.css` plus metadata in
   `frontend/themes/<family>/theme.json`; runtime themes are
   CSS-variable overrides (see [docs/themes.md](docs/themes.md)).
7. **Commit messages**: Conventional-Commits style —
   `type(scope): summary` with an explanatory body (why, not what).
   Scopes seen in history: `frontend`, `backend`, `catalog`, `apps`,
   `config`, `docker`, `ci`, `docs`, `assets`.
8. **Changelog**: user-visible changes also update
   `changelogs/<major.minor.patch>.md` in the same commit (see
   [RELEASES.md](RELEASES.md)).

## Pull requests

- CI must be green (gofmt, Go vet + race tests, SQL-store
  integration, frontend typecheck + build, Helm lint/render,
  plugin cross-builds, gitleaks).
- Describe what changed and how you verified it (commands run,
  screenshots for UI changes).

## Reporting bugs

Use the Bug report template and include: HarborMaster version, OS/arch,
deployment method, drydock plugin + version, exact reproduction
steps, and relevant logs (server log + the job log). Redact secrets,
tokens, and kubeconfig contents.
