# Branching model

How branches and tags work across the `goharbormaster`
repositories. The model is **GitHub Flow** (trunk-based) with one
exception: a long-lived `release/<major.minor>` branch on the core
repository for patch releases. No `develop` branch — at this
project size it is pure overhead.

## Core repository (`goharbormaster/harbormaster`)

- **`main` is the trunk** and is always releasable. Work lands via
  short-lived topic branches merged by squash PR once CI is green;
  head branches are deleted automatically after merge.
- **Topic branches:** `feat/<slug>`, `fix/<slug>`, `ci/<slug>`,
  `docs/<slug>`, `chore/<slug>` — lowercase kebab-case, merged
  within days, never long-lived.
- **`release/<major.minor>`** (e.g. `release/1.0`) is cut from
  `main` at release time (at the `vX.Y.Z` tag) and exists only to
  carry patch releases (`vX.Y.1`, `vX.Y.2`, …) while `main` moves
  on to the next minor. Fixes land on `main` first, then are
  cherry-picked (`git cherry-pick -x`) to the release branch.
- **Version bumps happen only at release cut**, on the release
  branch (or on `main` for a minor): the three version locations
  listed in [RELEASES.md](RELEASES.md) stay untouched during
  feature work.
- **Tags:** annotated `vMAJOR.MINOR.PATCH`, cut from `main`
  (minors/majors) or `release/<major.minor>` (patches). Tags are
  never moved or deleted — the release-tags ruleset enforces
  immutability; fix forward with a new patch tag instead.

```mermaid
gitGraph
    commit id: "v1.0.0" tag: "v1.0.0"
    branch release/1.0
    checkout main
    branch feat/neonsunset-theme
    commit id: "theme work"
    commit id: "polish"
    checkout main
    merge feat/neonsunset-theme id: "PR squash #101"
    branch fix/create-phantom
    commit id: "fix"
    checkout main
    merge fix/create-phantom id: "PR squash #102"
    commit id: "1.1.0" tag: "v1.1.0"
    checkout release/1.0
    cherry-pick id: "fix"
    commit id: "patch" tag: "v1.0.1"
```

## Plugin, template, site and rulesets repositories

(`drydock-*`, `barrelmen-*`/`barrelman-email`, `drydock-template`,
`barrelmen-template`, `goharbormaster.github.io`, `github-rulesets`)

- **`main`-only plus short topic branches.** No release branches:
  each repository releases independently by plain semver tag from
  `main` whenever it changes. Backports are unnecessary in
  practice because the plugin SDK protocol only ever grows
  additively — an older plugin build keeps working against a
  newer core.
- Same topic-branch naming and squash-merge flow as core.
- The site repo publishes from `main` as-is (GitHub Pages); the
  rulesets repo carries JSON-only changes, reviewed by diff.

```mermaid
gitGraph
    commit id: "v1.0.0" tag: "v1.0.0"
    branch fix/example
    commit id: "fix"
    checkout main
    merge fix/example id: "PR squash"
    commit id: "next" tag: "v1.1.0"
```

## Rulesets and direct pushes

Every repository has branch/tag rulesets (see the
`github-rulesets` repository): pull requests are required (0
approvals — single-maintainer org), reviews must be up to date,
conversations must be resolved, required status checks are the
repo's CI jobs in strict mode, and the release-tags ruleset makes
`v*` tags immutable. Repository admins are configured as
always-bypass actors for emergencies; the bypass is the exception,
not the routine path — normal changes go through PRs so the
required checks actually gate merges.

Direct-to-`main` pushes are acceptable for:

- documentation/changelog-only fixes,
- emergency fixes under the admin bypass (with the rationale
  recorded afterwards).

## Multi-repository features

A feature spanning core and plugins (for example an additive SDK
change plus plugin adoption) uses the **same branch slug in every
repository** (`feat/<slug>`), with linked PRs. Merge order at
release time: core first (additive protocol changes are safe for
older plugin binaries), then plugins — plugin modules pin the SDK
by released core version tag, so a plugin release waits for the
core tag it requires.

## Conventions summary

| Thing | Convention |
|---|---|
| Trunk | `main` (core + all plugins) |
| Topic branches | `feat/`, `fix/`, `ci/`, `docs/`, `chore/` + kebab slug; deleted after squash-merge |
| Release branches | core only: `release/<major.minor>`, cut at release, patches only |
| Tags | annotated `vMAJOR.MINOR.PATCH`; never moved/deleted |
| Version bumps | only at release cut, on the releasing branch |
| Merges | squash, one-line commit subject (see AGENTS.md) |
