# App catalog structure

At runtime the catalog is read from `<data-dir>/apps/` (default `./apps`):

```text
apps/
├── builtin/            # generated from scripts/apps/apps.yaml — do not hand-edit
│   └── <app-id>/
│       ├── app.yaml    # manifest (below)
│       ├── values.yaml # default Helm values (optional)
│       ├── README.md
│       └── icon.png
└── <custom-app>/       # uploaded via the Apps UI (app.yaml bundles)
    └── ...
```

Uploaded `.tgz` packages sit alongside as `<name>.tgz` files; for both custom forms the directory/archive name is the app ID. Apps synced from configured app repositories join the same catalog (see [app-repositories.md](app-repositories.md)).

`scripts/apps/apps.yaml` is the only catalog source in git. The generated `apps/` tree is **gitignored** and produced by `go run ./cmd/tools/makebuiltinapps` (`scripts/make_builtin_apps.sh/.ps1` wrappers, or `make apps`). Run the generator after checkout and whenever `apps.yaml` changes — also before `go test`, whose catalog validity test (below) reads the generated tree. CI and the Docker image build generate it themselves (the image bakes the tree in at build time). `-check` verifies a generated tree against the source without writing (text-file drift, stale `values.yaml`, missing `icon.png`); `-offline` keeps existing icons instead of downloading `iconURL`s. Building only selected apps is supported too: `-apps <id,id>` (repeatable, or positional IDs) generates/checks just those entries, `-list` prints the available IDs, and no selector means the full catalog as before. New entries start from the commented [`scripts/apps/app_template.yaml`](../scripts/apps/app_template.yaml).

## `app.yaml` manifest fields

| Field | Meaning |
|---|---|
| `name` | Display name |
| `version` | Display version (free-form, e.g. `Built-in Core`) |
| `category` | Catalog grouping |
| `type` | `helm` (remote chart via `helmRepoName`/`helmRepoURL`/`helmChart`, or a local chart dir), `manifest` (raw YAML files, applied via `kubectl apply`), `kustomize` (rendered with `kubectl kustomize`, then applied), `cni` / `cri` / `lb` (provisioning-managed components — not directly installable; `cri` container runtimes are selectable in the create-cluster form and the per-cluster Cluster Settings tab, and the selected runtime is installed on every node during preparation - every entry (containerd included) runs its `installScript` and declares a `socketPath` field used for kubeadm's `--cri-socket`), `csi` (storage drivers - listed under the Storage (CSI) picker in the create-cluster form and Cluster Settings, default None, installed through the app manager after provisioning), `gpu` (GPU device plugins - listed under the GPU Device Plugin picker in the create-cluster form and Cluster Settings, default None, installed through the app manager after provisioning), `oidc` (identity-provider definitions — selectable in the create-cluster form's *Cluster OIDC authentication* section and the per-cluster Cluster Settings tab, never installed onto a cluster) |
| `description` | Short description |
| `defaultNamespace` | Namespace used when the install dialog leaves it blank (otherwise `default`) |
| `helmRepoName` / `helmRepoURL` / `helmChart` | Remote Helm chart coordinates (`helm` type; repo name defaults to the app ID at install time). `oci://` references are pulled directly by Helm - no repository index is added or updated, and `helmChart` carries the full OCI reference |
| `installScript` | Shell run during provisioning: on the primary control plane for `cni` type (`{{.PodCIDR}}` substituted with the normalized pod CIDR), on every node during preparation for `cri` type (`{{.Fields.<key>}}` substituted from the cluster's `criFields`; every CRI entry has one, containerd included) - must be POSIX `sh` and idempotent; a builtin `csi`/`gpu` entry without a Helm chart runs it server-side after provisioning (KUBECONFIG set) |
| `requires` | Hard requirements: catalog IDs auto-installed before this app (skipped with `force`); `"a\|b"` means either alternative satisfies the requirement — if none is installed, the first listed alternative is auto-installed |
| `suggests` | Soft suggestions: catalog IDs shown as warnings only, never auto-installed |
| `fields` | Typed configuration fields for any app type — see below |

Catalog-source only (in `scripts/apps/apps.yaml`, not in the generated `app.yaml`): `id` (becomes the directory, API id and default release name), `values` / `readme` (written out as `values.yaml` / `README.md`; a default README is generated when `readme` is empty), and `iconURL` / `iconFile` / `iconColor` (icon download/file/generated fallback). For uploaded bundles, ship `icon.*` files next to `app.yaml` instead. If `type` is omitted in an uploaded bundle it is inferred: `helm` when a `chart.yaml` or `helmRepoURL` is present, `kustomize` when a `kustomization.yaml` is present, otherwise `manifest`.

## `fields`

Each entry is `ConnFieldSchema`-shaped: `key`, `label` (optional localized `labels` map), `type` (`text`/`password`/`number`/`select`/`credential`), `placeholder`, `default`, `required`, `options` (for `select`). Semantics depend on the app type:

- **Installable apps** (`helm`/`manifest`/`kustomize`): the install dialog renders the fields for any app that declares them. Entered values merge over field defaults (provided value wins, even when empty; undeclared keys are ignored) and are validated before install: `required` fields must be non-empty, `select` values must be among `options`, `number` values must parse as a number. The resolved map is exposed to the values template as `.Fields.<key>`. A `credential` field renders the Quartermaster picker (masked secret or `qm:<id>` reference); the reference is resolved server-side before templating and the secret is never persisted or logged.
- **`cri` runtime apps**: fields are rendered by the create-cluster form / Cluster Settings tab under the Container Runtime picker and stored on the cluster record as `criFields`; at preparation time the provisioner substitutes them into the app's `installScript` as `{{.Fields.<key>}}` (declared defaults first, configured values overlaid, empty values keep the default).
- **`csi` storage apps**: marked as storage drivers and listed under the Storage (CSI) picker (default: None). Once the cluster is up, the server installs the selected driver through the normal app install path (Helm): `csiFields` render the chart's values template and the picker's YAML editor supplies an additional values override (`csiValues`).
- **`gpu` device plugins**: marked as GPU device plugins and listed under the GPU Device Plugin picker (default: None). Same install path as `csi`: the selected operator is installed after provisioning, `gpuFields` render its values template and `gpuValues` is the additional YAML override.
- **`oidc` provider apps**: fields are **not** values-template input — nothing is installed. The create-cluster OIDC section / Cluster Settings tab render them per selected provider: `issuerUrl` and `clientId` bind to the cluster's apiserver OIDC config (`ClusterOIDCConfig.IssuerURL`/`ClientID`, applied as `--oidc-*` kubeadm init flags), and every other field is stored on the cluster record as `providerFields` (with `providerAppId` set to the provider app). A field with key `issuerUrl` **must be declared** (enforced by the catalog test below); the form renders the core `issuerUrl`/`clientId` inputs regardless and uses the declared fields for placeholders/defaults.

The create-cluster form and the cluster Settings tab share the CNI/CRI pickers (CRI-O selected, its cgroup-driver field beside the picker):

![Create-cluster form — CNI and CRI pickers](../assets/screenshots/create-cluster.png)

![Cluster Settings tab — CNI and CRI pickers](../assets/screenshots/cluster-settings.png)

`values.yaml` (builtin entries: the `values:` block) becomes the install dialog's default values. At install time it is rendered as a Go `text/template` with `missingkey=error` and one helper, `quote` (`strconv.Quote`), over the context `{Name, Domain, Nodes, Fields}` — the target cluster's name/domain/nodes plus the resolved `.Fields.<key>` map. Before template rendering, Quartermaster references (`{{ Quartermaster.<name-or-id> }}` / `{{ qm:<id> }}`) are replaced server-side with the vault secret; an unknown reference aborts the install and the secret is never persisted or logged. Referencing an undeclared field key fails the install. Quote string values in the template (`{{ .Fields.adminPassword | quote }}`); write `number` fields bare (`replicas: {{ .Fields.replicaCount }}`) so they stay numeric. Only Helm installs render a values file. `README.md` is rendered (markdown, escaped) in the app detail dialog. `icon.png` (or any `icon.*`/`logo.*` file) is shown in the catalog grid; missing icons fall back to a generated placeholder.

## Install validation

At install time the catalog manager (`internal/apps`) resolves the target and validates before any exec (`resolveInstallTarget`):

1. `cni`/`cri`/`lb`/`oidc` apps are rejected — they are provisioning-managed (or, for `oidc`, referenced by cluster OIDC config instead).
2. Namespace (request value → `defaultNamespace` → `default`) must be a DNS-1123 label, ≤63 chars; release name (request value → app ID) likewise, ≤53 chars.
3. Declared `fields` are merged with defaults and validated (above).

Remote Helm installs run with an isolated per-install `HELM_CONFIG_HOME`/`HELM_CACHE_HOME` so concurrent installs never race on shared repo state. Uploaded archives are extracted with zip-slip protection (entries escaping the target directory are skipped) plus per-file (100 MB), total (512 MB) and file-count (10000) caps.

Installed-app inventories (Helm releases and labeled manifest apps) resolve Web-UI access URLs per instance: every Ingress host first (root path only, de-duplicated; https when TLS is configured; wildcard hosts get the release name substituted), then a LoadBalancer service, then a NodePort service via the first control-plane node's IP (else the first node with an IP). Ownership is matched by Helm's `app.kubernetes.io/instance` label, else HarborMaster's release tracking label, else an object name equal to or prefixed by the release name. When an endpoint exists, the cluster workspace's installed-apps list shows a link to it; apps that only expose ClusterIP services get no link.

## Catalog validity test

`TestBuiltinCatalogValidity` (`internal/apps/catalog_test.go`, run via `go test ./internal/apps/`) guards the generated builtin catalog. It requires, for every builtin app: non-empty `name` and archive path, and per-type shape — `helm` needs `helmRepoURL` and `helmChart`; `cni` needs a non-empty `installScript`; `cri` needs a non-empty `installScript`; `oidc` needs a non-empty `fields` list containing `issuerUrl` with non-empty keys; `lb`/`manifest`/`kustomize` need nothing extra; any other `type` fails. For any type, declared fields must have unique non-empty keys, a `type` in `{"", text, password, number, select, credential}`, and non-empty `options` for `select` fields. `requires` entries (each `a|b` alternative) and `suggests` entries must reference existing builtin catalog IDs. The test also pins a minimum catalog size (≥20 builtin apps) and specific regression entries.
