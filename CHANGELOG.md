# Changelog

Per-release notes live in [`changelogs/`](changelogs/), one file per
version. This file routes to the current version and lists every
published changelog.

Format: [Keep a Changelog](https://keepachangelog.com/).
Versioning: [Semantic Versioning](https://semver.org/). Each
major version line carries a nautical codename (see
[RELEASES.md](RELEASES.md#release-names)).

## Current version

**[1.2.0](changelogs/1.2.0.md)** - unreleased

## Versions

- [1.2.0](changelogs/1.2.0.md) - unreleased
- [1.1.0](changelogs/1.1.0.md) - 2026-12-21
- [1.0.2](changelogs/1.0.2.md) - 2026-12-17
- [1.0.1](changelogs/1.0.1.md) — 2026-12-17
- [1.0.0](changelogs/1.0.0.md) — Maiden Voyage — 2026-12-16

## Keeping the changelog current

After **every commit** that adds, changes, fixes, or removes
user-visible behavior, update `changelogs/<current-version>.md`
in the same commit, in the matching section. The current file is
a living document until its release is cut; then it is frozen and
a new file starts. Docs-only, test-only, and internal-refactor
commits need no entry unless behavior is visible to users.

## Adding a new version

1. Create `changelogs/<version>.md` with the release notes.
2. Add the version above and point **Current version** at it.
3. Bump the version in `internal/cmd/config.go` (`Version`),
   `deploy/helm/harbormaster/Chart.yaml` (`version`/`appVersion`),
   and `frontend-react/package.json` (`version`). Release builds
   also stamp the git tag over the compiled-in default via `-X`
   ldflags (`.github/workflows/release.yml`).
