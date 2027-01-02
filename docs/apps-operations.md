# Installing and managing apps

The **Apps** view (header nav) is the catalog; the **Apps** tab of a
cluster page is where you install and manage them on that cluster. Both
need `apps:read`; installing needs `apps:install`, uninstalling
`apps:uninstall`.

## The catalog

Every card shows the app's icon, category, source (Built-in, Remote from
an app repository, Custom) and its requirements:

- **Requires** - hard dependencies. `a` or `a|b` groups: an alternative
  satisfies the group, and if none is installed the first alternative is
  installed automatically before the app (skip that with **Force** in the
  install dialog). For a multi-alternative group the install dialog lets
  you pick which one to install, and the bundle wizard asks the same for
  each app of the bundle.
- **Suggested** - soft hints only, shown as warnings; never installed
  automatically.

CNI, CRI, LB and OIDC-provider apps are provisioning components, not
installable apps: they only appear in the create-cluster / settings
pickers (a CSI driver is both - selectable at provisioning time *and*
installable here).

## Installing

The install dialog renders the app's declared fields (typed inputs with
defaults and validation) and the Helm values editor - a syntax-highlighted
YAML editor prefilled with the catalog's `values.yaml` template. Values
templates can use `{{ .Fields.<key> }}`, `{{ .Domain }}`,
`{{ .ClusterName }}` and Quartermaster references (`{{ Quartermaster.<name> }}`
or `{{ qm:<id> }}`, see [quartermaster.md](quartermaster.md)). Before
installing, expand the **Structure preview** to see the resources the
app will create as a graph or a grouped list (rendered with the current
values; Helm, manifest and kustomize apps).

Installs run as jobs (visible in the Logs tab and Jobs view). Requirements
are installed first, then the app itself (`helm upgrade --install` for Helm
apps, `kubectl apply` for manifests/kustomize).

## Installed apps

The installed table lists each Helm release with its namespace, chart
version, app version, status and actions:

- **Status** is the Helm release status, refined: a release whose workloads
  (Deployments/StatefulSets/DaemonSets) are not ready yet shows `pending`
  instead of `deployed`, so an app is not "ready" while its pods are still
  starting.
- **URL** - every access link resolved from the release's Ingress hosts
  (root path only, never `/api`-style prefixes; one link per host), then
  LoadBalancer, then NodePort. App hosts are registered in the cluster DNS
  zone for all of them.
- **Edit values** - loads the release's user-supplied values
  (`helm get values`) into the YAML editor and saves them through the
  update job (`helm upgrade --install` with the new values).
- **Uninstall** - removes the release (and its objects).

Both tables have sortable headers and a multi-select column: selecting
rows enables bulk actions (uninstall releases / delete manifest groups),
which run one app at a time.

Manifest/kustomize apps are listed separately, grouped by app instance;
their objects are tracked by the `harbormaster.io/app` label and can be
deleted by label.

Curated sets of apps with a resolved order are **bundles** - see
[bundles.md](bundles.md) for the install wizard.

## App hosts and DNS

When a zone exists for the cluster's `clusterDomain`, installing or
updating an app automatically stores the ingress hosts it exposes as A
records in the zone (`clusterId: app:<cluster>`), so the embedded DNS
server answers them - see [networks.md](networks.md). Records created that
way show source `app`; the zone view's manual sync remains available for
on-demand refreshes. ExternalDNS can register hosts itself through the
webhook instead.

## App repositories

The catalog can be extended with git or local repositories - see
[app-repositories.md](app-repositories.md). Repository apps are read-only
in the UI (`Remote`).
