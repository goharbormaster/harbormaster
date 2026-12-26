# Updates: Kubernetes upgrades, app updates, Pluto

Every cluster page has an **Update** tab covering installed-app
updates, in-place Kubernetes upgrades, and a [Pluto](https://pluto.docs.fairwinds.com)
deprecation review against a target Kubernetes version.

Endpoints (all under `/api/clusters/{id}`):

| Endpoint | Purpose | Permission |
|---|---|---|
| `GET /updates` | overview: versions, app updates, Pluto status | `apps:read` |
| `POST /updates/pluto-scan` | Pluto scan for a target version | `apps:read` |
| `POST /updates/app` | update one installed app | `apps:install` |
| `POST /updates/kubernetes` | start a Kubernetes upgrade | `clusters:deploy` |
| `GET /apps/{ns}/{release}/values` | load an installed Helm release's current values (Edit values) | `apps:read` |
| `POST /apps/{ns}/{release}/values` | save edited values through the update job | `apps:install` |

## Application updates

The tab lists every installed app instance — Helm releases and
HarborMaster-managed manifest/Kustomize bundles — with installed
version, latest available version, and **Update available** when
they differ:

- **Helm releases**: installed chart version from the release,
  app version shown alongside. Latest version comes from the
  chart repo's `index.yaml` (highest version entry; cached 5m in
  memory). If the catalog entry has no repo URL or no chart name
  (e.g. a local `.tgz` package), the catalog version is the latest.
  A lookup failure leaves the row with a note, not an error state.
- **Manifest/Kustomize instances**: compared against the current
  catalog version using the `harbormaster.io/app-version` label
  stamped at install time (only when the catalog version is
  non-empty). Untagged instances (installed before tagging) report
  **Update available**; updating re-applies the current catalog
  manifests and starts tagging.

**Update** (`POST /updates/app`) re-runs the app's install as a
tracked job (action `update`): Helm apps via `helm upgrade
--install` with no values file sent, so Helm keeps the previous
release's values (values edited through the installed-apps *Edit values*
dialog are sent instead); manifest/Kustomize apps via `kubectl apply`.
`{{ Quartermaster.<name-or-id> }}` / `{{ qm:<id> }}` templating in
values and rendered manifests is resolved server-side on update.
Objects removed from a newer manifest bundle are not pruned
(plain `kubectl apply` never deletes). Releases matching no
catalog app are listed as **Not in catalog** and cannot be
auto-updated.

## Kubernetes upgrades

Current version is the live apiserver version when inspectable,
else the stored version. The target selector offers the current
minor (labelled latest patch) and the next three minors. Upgrades
run over SSH following the kubeadm flow (`UpgradeCluster`):

1. First control plane: switch the node package repo to the target
   minor (`pkgs.k8s.io/core:/stable:/v1.36/...`), upgrade kubeadm,
   `kubeadm upgrade apply <version> --yes`, wait for the apiserver,
   upgrade kubelet/kubectl, restart kubelet.
2. Secondary control planes: package upgrade, `kubeadm upgrade
   node`, kubelet/kubectl upgrade, kubelet restart.
3. Workers (in parallel): best-effort drain via the first control
   plane's kubeconfig, then the same `kubeadm upgrade node` flow,
   then uncordon.

Rules enforced server-side (`ValidateK8sUpgradeTarget`):

- Same major; same minor (patch refresh — the target repo's latest
  patch is installed) or exactly the next minor. `v1.35 → v1.37`
  is rejected with instructions to upgrade to `v1.36` first; major
  changes and downgrades are rejected. The handler reduces the
  target to its minor (`vX.Y`); the patch installed is the latest
  the target-minor package repo provides.
- The UI enables **Upgrade Kubernetes** only for a newer target;
  same-minor patch refresh is accepted by the API but not offered
  as an enabled action.
- Tracked job, action `k8s-upgrade` (45m timeout). On success the
  stored Kubernetes version is set to the target minor.
- Version verification: before `kubeadm upgrade apply` the installed
  kubeadm binary's version is asserted, and after each node's
  kubelet upgrade `kubelet --version` must report the target minor —
  on mismatch the step is retried once, and a still-stale kubelet
  fails the job loudly instead of reporting success with old
  kubelets.
- External (imported) clusters cannot be upgraded this way — no
  SSH-managed nodes. Upgrade those control planes externally.

## Pluto deprecation review

Selecting a **newer** target in the UI automatically starts a scan
(`POST /updates/pluto-scan`); no scan runs for the current version.
The handler timeout is 6m; each Pluto sub-scan times out at 2m.
Coverage, deduped across sources (helm > catalog-files >
api-resources; removed findings first):

- live Helm releases (`pluto detect-helm`),
- live API resources (`pluto detect-api-resources`),
- source manifests of installed catalog manifest/Kustomize apps
  (`pluto detect-files`).

Each finding shows the resource, its current `apiVersion`, whether
it is **deprecated** or **removed** in the target (and in which
release), and Pluto's replacement `apiVersion`. For catalog app
instances the suggested correction includes updating that app to
its latest version — the **Apply update** button runs the same
tracked app update as the applications table. Findings with no
catalog owner need manual fixes (edit source manifests/chart
values, or replace the resource).

Safety gates are UI-side only — the upgrade endpoint does not
check scan state or acknowledgement:

- **Upgrade Kubernetes** stays disabled until the scan for the
  selected target has returned.
- If any finding is *removed* in the target version, the UI
  additionally requires ticking the acknowledgement checkbox.

### Pluto binary provisioning

Pluto is resolved (in order) from:

1. an explicit binary path configured in **Settings → Pluto**
   (`pluto.binPath`), falling back to `HARBORMASTER_PLUTO_BIN`
   (a missing file at the configured path is an error, never
   silently ignored, and PATH/cache are not consulted);
2. `pluto` on the server host's `PATH`;
3. a previously downloaded copy in `<data-dir>/tools/pluto/`;
4. **automatic download** of the latest Fairwinds Pluto release
   from GitHub for the server's OS/architecture, when enabled
   (**Settings → Pluto**, `pluto.allowDownload`, default on).
   The download is SHA-256-verified against the release's
   `checksums.txt` and refused on mismatch.
   `HARBORMASTER_PLUTO_NO_DOWNLOAD` set to any value except
   `0`/`false`/`no` is a hard kill-switch disabling step 4
   regardless of the settings toggle.

**Settings → Pluto** (`GET /api/pluto/status`,
`settings:read`) shows the resolved binary (version/source/path)
and offers **Download latest Pluto** (`POST /api/pluto/download`,
`drydocks:manage`); changes apply live without a restart.
Status lookup never downloads.

When no binary is available, scans return `available:false` with
an error and no findings; everything else keeps working. See also
[Settings](settings.md) and [Security](security.md).
