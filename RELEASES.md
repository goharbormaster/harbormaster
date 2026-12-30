# Releases

How HarborMaster versions are cut and published.

## Current status

**1.0.0 "Maiden Voyage" is code-complete and passed full
pre-release verification on 2026-12-16** (Go build/vet/tests,
frontend typecheck/build + npm audit, govulncheck 0 reachable,
Helm lint/render, Docker image build + fresh-volume smoke,
clean-room first-start smoke). The initial release was cut fresh
privately on 2026-12-16 from current `main` (after an earlier
private tag/release were deleted the same day), including the
provisioner package-lock fixes; all repositories are public as of
2026-12-16 — see
[Cutting a release](#cutting-a-release).

**1.0.1** (2026-12-17) is a patch release: documentation updates,
the gRPC 1.83.2 security update, hardened release publishing
(`fail_on_unmatched_files`), rebuilt plugin releases with assets,
and the plugin Dependabot `go.mod` fix (released SDK module
instead of a local `replace`).

**1.0.2** (2026-12-17) is a patch release fixing plugin installs
from GitHub releases (`drydock`/`barrelman install` matched assets by
repository name only; it now recognizes the published
`harbormaster-<name>` / `barrelman-<name>` prefixes and `.hbp`
tarballs).

**1.2.0** (2026-12-27) is a minor release on the Maiden Voyage line:
network management and DNS (address pools with usage, DNS zones/records
with PTR, the embedded DNS server, ExternalDNS webhook, ingress relay),
Quartermaster coverage everywhere, builtin groups `network-admin` and
`developer`, stored metric history with configurable retention, app
bundles, and the Bilge garbage collector. See
[changelogs/1.2.0.md](changelogs/1.2.0.md).

**1.1.0** (2026-12-21) is a minor release on the Maiden Voyage
line: persistent login sessions (entity store or optional Redis
backend), OIDC/LDAP group mapping onto local groups with permission
presets replacing the role model (Users & Groups tables,
`api:access` for bearer tokens), storage (CSI) selection at cluster
create and in Cluster Settings with a YAML values editor, cluster
blueprints (builtin starters, form editing, YAML import/export,
save-as), a broader catalog (Antrea, Kube-router, cri-dockerd,
TopoLVM, Democratic-CSI, CDI), the jobs domain column and filter,
live capacity in Monitoring and Quick Inspect, versioned SQL schema
migrations, and the new `docs/auth.md` guide plus animated UI demos.

## Versioning

Semantic Versioning (`vMAJOR.MINOR.PATCH` git tags):

- **Major** — incompatible changes (API, config, data layout).
- **Minor** — backward-compatible features.
- **Patch** — backward-compatible fixes.

The current version lives in three places and must stay in sync
(CI does not check this — verify before tagging). All three read
`1.2.0` today:

| Location | Field |
|---|---|
| `internal/cmd/config.go` | `Version` |
| `deploy/helm/harbormaster/Chart.yaml` | `version` + `appVersion` |
| `frontend/package.json` | `version` |

Release builds stamp `Version` from the git tag via `-X` ldflags
(`.github/workflows/release.yml`), tag verbatim including the
leading `v`, overriding the compiled-in default.

## Release names

Git tags stay plain semver (`v1.0.0`), but each **major** version
line carries a nautical codename. The codename appears on the
major release (`x.0.0`) — GitHub Release title and changelog
heading — while minor and patch releases within the line stay
plain semver:

| Major | Codename | First released as |
|---|---|---|
| 1.x | Maiden Voyage | 1.0.0 |

Pick the next major's codename at release-cut time and record it
in the table above (plus the changelog heading) before tagging.
Future pool (unassigned): Following Seas, Fair Winds, High
Water, Home Port, Open Ocean, Cast Off. Plugin repositories
(drydocks/barrelmen) keep plain semver tags — codenames are for
HarborMaster core releases only.

## Changelog policy

- One file per version under `changelogs/` (`changelogs/1.0.0.md`),
  edited **in the same commits** that implement user-visible changes.
- Root `CHANGELOG.md` routes to the current version's file; update
  it when the current version changes.
- GitHub Release notes **are** taken from the changelog file:
  `release.yml` copies `changelogs/<version>.md` (heading and
  release-date line stripped) into the release body via
  `body_path` and attaches only `dist/*`. A tag without a matching
  changelog file fails the release workflow (release candidates
  fall back to the base version's file, see
  [Release candidates](#release-candidates)).

## Repository format (SHA-256)

All HarborMaster repositories (core, drydocks, barrelmen, templates,
website, rulesets) use the SHA-256 Git object format
(`extensions.objectformat=sha256`, 64-char commit hashes):

- Pushing/cloning requires a git build with SHA-256 support
  (git ≥ 2.47 recommended); older clients fail with
  "mismatched algorithms" or "receiving end does not support this
  repository's hash algorithm".
- CI workflows already carry the two workarounds SHA-256 needs:
  `fetch-depth: 0` on every `actions/checkout` step (fetch by ref,
  not by raw SHA — SHA-256 remotes reject fetch-by-OID) and
  `GIT_DEFAULT_OBJECT_FORMAT` + `GIT_DEFAULT_HASH` env plus a
  pre-checkout `git config --global init.default* sha256` step
  (runner git defaults to SHA-1 repos otherwise).
- Branch/tag rulesets for every repository live in the
  `github-rulesets` repository (one folder per project). They only
  **enforce** once a repository is public (or the org is on GitHub
  Team) — import them while private, then publicize.

## Cutting a release

1. **Bump versions** in the three locations; finalize
   `changelogs/<new-version>.md` and point `CHANGELOG.md` at it.
   For a major release (`x.0.0`), also choose the line's codename
   (see Release names) and put it in the changelog heading and the
   root `CHANGELOG.md` entry. The release workflow titles the
   GitHub Release automatically: major releases take the codename
   from the changelog heading, while minor/patch releases are
   titled plainly `HarborMaster X.Y.Z`.
2. **README/docs sanity pass**: version references, screenshots
   if the UI changed materially.
3. **Verify locally**:
   ```bash
   make vet test typecheck
   make frontend && go build ./...   # embedded UI must not 503
   helm lint deploy/helm/harbormaster && helm template deploy/helm/harbormaster > /dev/null
   docker build -f deploy/docker/Dockerfile -t harbormaster:rc .  # required — packaging regressions
   # (e.g. apt package names) only surface here; smoke-test the result
   go run golang.org/x/vuln/cmd/govulncheck@latest ./...
   npm --prefix frontend audit --audit-level=high
   ```
4. **Publish the repositories, then tag** `vX.Y.Z` and push.
   Push every repository (core, drydocks, barrelmen, templates,
   website), make them public, and apply the rulesets from the
   `github-rulesets` repository (see its README) so protection is
   enforced from day one. The tag push starts the publish pipeline
   (step 5), which ends by creating the GitHub Release with:
   - binaries for linux/darwin/windows × amd64/arm64
     (`dist/harbormaster-<os>-<arch>[.exe]`),
   - one SPDX JSON SBOM per installable artifact
     (`dist/<artifact>.sbom.spdx.json`),
   - `checksums.txt` (SHA-256 over `dist/*`, SBOMs included),
   - a build-provenance attestation over `dist/*`
     (`actions/attest-build-provenance`),
   - a GitHub Release whose body is `changelogs/<version>.md`.
5. **Publish image/chart/release** - one ordered pipeline,
    `publish.yml`, runs on the tag push and chains the stages with
    `needs` (a failed stage stops the rest):
    - `docker.yml` first: pushes `ghcr.io/goharbormaster/harbormaster`
      (`latest` on the default branch, short SHA, semver tag;
      multi-arch amd64/arm64). The image bundles kubectl, Helm,
      Pluto, Trivy, kubelogin and aws-iam-authenticator. Pluto and
      Trivy are SHA-256-verified at build time; kubectl and Helm
      are pinned-version downloads only. BuildKit embeds SBOM and
      provenance attestations in the image manifest, and the image
      digest is attested with `actions/attest-build-provenance`.
    - `helm.yml` next: lints/renders/packages the chart, generates its
      SPDX SBOM, attests provenance for both, and pushes the chart to
      `oci://ghcr.io/goharbormaster/charts` (the chart name from
      `Chart.yaml` resolves to `.../charts/harbormaster`).
    - `release.yml` last: publishes the binaries, SBOMs, `checksums.txt`
      and the GitHub Release (marked pre-release with the RC banner when
      the tag contains `-`), then attests the release assets.
    Each stage is still re-runnable on its own
    (`gh workflow run <stage>.yml --ref <tag>`).
6. **Smoke-test the artifacts** (download the binary or pull the
   image, serve on loopback, open the UI).

## Verifying a release

Each artifact is attested with the workflow that built it, so `gh`
can check it against this repository:

```bash
gh attestation verify dist/harbormaster-linux-amd64 --repo goharbormaster/harbormaster
gh attestation verify harbormaster-1.3.0.tgz --repo goharbormaster/harbormaster
gh attestation verify oci://ghcr.io/goharbormaster/harbormaster:1.3.0 --repo goharbormaster/harbormaster
```

The image also carries in-manifest SBOM and provenance attestations
from BuildKit (`docker buildx imagetools inspect ghcr.io/goharbormaster/harbormaster:1.3.0`).
The release SBOMs (`dist/*.sbom.spdx.json`) are part of the attested
assets and of `checksums.txt`.

## Release candidates

Pre-release builds use semver pre-release tags on the release
branch: `vX.Y.Z-rcN` (e.g. `v1.1.0-rc1`). They exercise the
full release pipeline without claiming the final version:

- On an RC tag, `publish.yml` runs the same ordered chain
  (`docker` → `helm` → release); `release.yml` detects the `-` in the tag.
- `release.yml` marks the GitHub Release as a **pre-release**
  (`prerelease` is set whenever the tag contains `-`) and prepends
  a release-candidate banner to the notes.
- Changelog for an RC: `changelogs/<X.Y.Z-rcN>.md` when present,
  otherwise the base version's `changelogs/<X.Y.Z>.md` is reused.
- `docker.yml` publishes
  `ghcr.io/goharbormaster/harbormaster:X.Y.Z-rcN` (plus the short
  SHA) but **not** `latest` - `docker/metadata-action`'s
  `latest=auto` skips pre-releases.
- `helm.yml` packages the chart under the tag's version
  (`X.Y.Z-rcN`) so an RC chart never overwrites the final `X.Y.Z`
  chart in GHCR.
- The three version locations stay at the final version during RC
  testing - the tag, not the files, carries the `-rcN` suffix;
  binaries are stamped from the tag via ldflags.

## Support policy

- The latest minor release receives bug fixes; older minors get
  critical fixes at maintainer discretion.
- Security fixes ship as a new patch version. Report
  vulnerabilities privately (see [docs/security.md](docs/security.md)),
  not via public issues.
