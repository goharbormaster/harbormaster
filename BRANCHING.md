# Branching model

How branches and tags work across the `goharbormaster`
repositories. The model is **GitHub Flow** (trunk-based) with a
long-lived `release/<version>` integration branch per release
(e.g. `release/1.1.0`): features land on it through topic
branches, and when the release is done the branch is merged into
`main` and tagged. There is no `develop` branch.

## Core repository (`goharbormaster/harbormaster`)

- **`main` is the trunk** and is always releasable. Work lands via
  short-lived topic branches merged by squash PR once CI is green;
  head branches are deleted after merge (explicitly on merge —
  the repositories do not enable auto-delete).
- **Topic branches:** `feat/<slug>`, `fix/<slug>`, `ci/<slug>`,
  `docs/<slug>`, `chore/<slug>` — lowercase kebab-case, merged
  within days, never long-lived. During a release they branch
  from `release/<version>` and merge back into it by squash PR;
  outside a release they branch from and merge into `main`.
  **Bot branches** are the exception:
  `dependabot/<ecosystem>/...` (Dependabot) and
  `sync/shared-files-<run-id>` (the cross-repo sync app).
- **`release/<version>`** (e.g. `release/1.1.0`) is the
  integration branch for one release, cut from `main` when the
  release cycle starts. Features and fixes for the release land
  on it through topic branches; the version locations and
  `changelogs/<version>.md` are finalized on it. Release
  candidates (`vX.Y.Z-rc.N`) are tagged **on the release branch
  itself** - it is merged into `main` only at the final release. When
  the release work is done, the branch is merged into `main` (PR) and
  `vX.Y.Z` is tagged there. The branch then stays available for
  patch maintenance of that line (`vX.Y.1`, …: fixes are
  cherry-picked from `main` or developed on topic branches based
  on the release branch).
- **Version bumps happen only at release cut**, on the release
  branch: the three version locations listed in
  [RELEASES.md](RELEASES.md) stay untouched during feature work.
- **Tags:** annotated `vMAJOR.MINOR.PATCH`, cut from `main` after
  the release branch merges (patch tags may be cut from the
  release branch directly). Published tags are never moved or
  deleted — the release-tags ruleset enforces immutability for
  non-admins; fix forward with a new patch tag instead. (A tag
  cut privately before the first public release may be recut.)

```mermaid
gitGraph
    commit id: "v1.0.0" tag: "v1.0.0"
    branch release/1.1.0
    checkout release/1.1.0
    branch feat/neonsunset-theme
    commit id: "theme work"
    commit id: "polish"
    checkout release/1.1.0
    merge feat/neonsunset-theme id: "PR squash #101"
    branch fix/create-phantom
    commit id: "fix"
    checkout release/1.1.0
    merge fix/create-phantom id: "PR squash #102"
    commit id: "1.1.0" tag: "v1.1.0"
    checkout main
    merge release/1.1.0 id: "PR squash #103"
    checkout release/1.1.0
    branch fix/patch-only
    commit id: "patch fix"
    checkout release/1.1.0
    merge fix/patch-only id: "PR squash #104"
    commit id: "patch" tag: "v1.1.1"
```

## Plugin, template, site and rulesets repositories

(`drydock-*`, `barrelmen-*`/`barrelman-email`, `drydock-template`,
`barrelmen-template`, `goharbormaster.github.io`, `github-rulesets`)

- **Same release-integration flow as core.** Each repository
  releases independently, but plugin development also goes through
  a `release/<version>` branch (e.g. `release/1.2.0`): cut from
  `main` when the release cycle starts, features and fixes merge
  into it from topic branches, and when the work is done the
  branch merges back into `main` and is tagged `vX.Y.Z`. The
  branch stays for patch maintenance of that line. Backports are
  rare in practice because the plugin SDK protocol only ever grows
  additively — an older plugin build keeps working against a
  newer core.
- Same topic-branch naming and squash-merge flow as core
  (including the `dependabot/` and `sync/` bot-branch exceptions;
  sync PRs land on `sync/shared-files-<run-id>` branches).
- The site repo publishes from `main` as-is (GitHub Pages). The
  `github-rulesets` folder carries JSON-only changes, reviewed
  by diff; it is currently a local-only working copy (no GitHub
  remote yet) — its files are the source for the repo rulesets
  applied via the API.

```mermaid
gitGraph
    commit id: "v1.0.0" tag: "v1.0.0"
    branch release/1.1.0
    checkout release/1.1.0
    branch fix/example
    commit id: "fix"
    checkout release/1.1.0
    merge fix/example id: "PR squash #201"
    commit id: "next" tag: "v1.1.0"
    checkout main
    merge release/1.1.0 id: "PR squash #202"
```

## Rulesets and direct pushes

Every repository has branch/tag rulesets (see the
`github-rulesets` repository): pull requests are required (0
approvals — single-maintainer org), reviews must be up to date,
conversations must be resolved, and the release-tags ruleset
makes `v*` tags immutable. There is **no required-status-checks
rule**: CI still runs on PRs and pushes for visibility but does
not gate merges. (In these SHA-256 repositories, required-check
evaluation against the merge commit blocked normal merges
despite all head checks green — “Expected — Waiting for status
to be reported” — so the rule was removed fleet-wide on
2026-12-17.) Repository admins are configured as always-bypass
actors. In this single-maintainer org the admin bypass is used
routinely for:

- **main pushes without CI**: direct-to-`main` commits carry
  `[skip ci]` in the subject (fleet sync/CI fixes historically
  landed this way), and template repos skip CI the same way —
  they are scaffolds with no release artifacts;
- **admin merges** when checks are intentionally skipped
  (docs-only `paths-ignore`, `[skip ci]` commits). With no
  required-checks rule, normal squash merges work in the common
  case without bypass.

**Tag pushes are with CI**: release/version commits that will
be tagged must not carry `[skip ci]`, so tag-triggered workflows
(Release/Docker/Helm, plugin releases) run. Normal changes go
through PRs so CI runs on the diff and changes are reviewed
before merge, even though checks do not gate.

Direct-to-`main` pushes are acceptable for:

- documentation/changelog-only fixes,
- fleet-wide CI/release workflow fixes synced across repos,
- emergency fixes under the admin bypass (with the rationale
  recorded in the commit message or PR body).

## Multi-repository features

A feature spanning core and plugins (for example an additive SDK
change plus plugin adoption) uses the **same branch slug in every
repository** (`feat/<slug>`), with linked PRs. Merge order at
release time: core first (additive protocol changes are safe for
older plugin binaries), then plugins. Plugin modules require a
released core SDK version in `go.mod` (no committed local
`replace`, so Dependabot can update them), so a plugin
dependency bump waits for the core tag it requires — but plugin
CI/release workflows build against the SDK checkout from core
`main` (replace rewritten, then `go mod tidy`), so plugin
binaries may be built against newer SDK code than the committed
requirement. Merge plugins after core so SDK `main` carries the
needed changes.

## Conventions summary

| Thing | Convention |
|---|---|
| Trunk | `main` (core + all plugins) |
| Topic branches | `feat/`, `fix/`, `ci/`, `docs/`, `chore/` + kebab slug; from `main` or a release branch, merged back into it; deleted after squash-merge |
| Bot branches | `dependabot/<ecosystem>/...`, `sync/shared-files-<run-id>` |
| Release branches | `release/<version>` cut from `main`; topic branches merge into it; merged back to `main` at release, kept for patches |
| Tags | annotated `vMAJOR.MINOR.PATCH`: released from `main` after the release branch merges, patches from the release branch; published tags never moved/deleted |
| Version bumps | only at release cut, on the release branch |
| Merges | squash, one-line commit subject (see AGENTS.md) |
