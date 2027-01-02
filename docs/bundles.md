# App bundles

A **bundle** is a named, ordered set of catalog apps installed together - a
curated starting point ("base", "gitops", "observability", ...) instead of
picking apps one by one.

Browse them in **Apps → Bundles** (header: Apps dropdown → Bundles). Cards
show the bundle's apps count and source; **Info** opens the detail card with
the resolved app list (each app clickable to its own info modal) and the
bundle README.

## Where they live

`scripts/bundles/bundles.yaml` is the only source in git. The generator writes one
directory per bundle:

```text
bundles/
└── builtin/
    └── <id>/
        ├── bundle.yaml
        └── README.md    # when the definition has a readme
```

`bundles/` is gitignored build output; the server seeds it into
`<data-dir>/bundles/builtin` on first start. The data-dir tree:

```text
<data-dir>/bundles/
├── builtin/
│   └── <id>/
│       ├── bundle.yaml
│       └── README.md            # when the definition has a readme
├── <id>/                        # uploaded through the UI
│   ├── <id>.yaml
│   └── README.md                # when the bundle has a readme
└── repos/
    └── <slug>/                  # one per app repository
        └── <id>/
            ├── <id>.yaml
            └── README.md
```

Uploaded bundle YAML accepts the `bundles:` envelope or a single bundle
object; each bundle in the file gets its own `<id>/` directory. Flat
`<name>.yaml` files from older versions are still read.

Bundles can also come from configured app repositories: every repository
sync imports `bundles.yaml`/`bundles.yml` at the repository root and
`bundles/*.yaml|yml`. Each imported bundle is written to its own
`<data-dir>/bundles/repos/<slug>/<id>/` directory (`<id>.yaml` plus
`README.md`). These load with source `repository` and appear under the
**Repository** filter chip; removing the repository (or its bundles) prunes
the synced tree. See [app-repositories.md](app-repositories.md).

```bash
make bundles                                   # or: go run ./cmd/tools/makebuiltinbundles
go run ./cmd/tools/makebuiltinbundles -check    # drift check (also stale dirs)
```

New entries start from [`scripts/bundles/bundle_template.yaml`](../scripts/bundles/bundle_template.yaml).

## Ordering and `extends`

Each app entry has an `order`. A bundle that `extends` others is resolved
top-down:

1. Every extended bundle's resolved apps come first (in the order they are
   listed), keeping their relative order.
2. The extending bundle's own apps continue **after the last inherited
   order number**: `offset = max(inherited order)`, so its `order: 1`
   becomes `offset + 1`.

Example: `base` has orders 1-3; `gitops` extends it and declares
`gitlab|gitea` at 1 and `argocd` at 2 → resolved as 4 and 5. With several
parents the offsets accumulate. Duplicate apps keep their first position,
and cycles or unknown parents are rejected.

`a|b` entries are alternatives: the first installed, or catalog-available,
alternative wins.

A bundle may carry an `icon:` - a Lucide icon name in kebab-case (for
example `database` or `git-branch`) shown in the bundle card tile. Unknown
or missing names fall back to the generic layers glyph.

## API

| Endpoint | Permission | Purpose |
|---|---|---|
| `GET /api/bundles` | `apps:read` | every bundle with its extends chain resolved |
| `POST /api/bundles` | `apps:catalog` | upload a bundle YAML (multipart `file`); validated against the existing set (ids must be letters, digits, `.`, `_` or `-`), stored under `<data-dir>/bundles/`; an existing file name or bundle id is refused (409) |
| `POST /api/clusters/{id}/bundles/install` | `apps:install` | install a bundle into a cluster as one job (body: `bundleId`, `name`, `steps[{appId, namespace, release, valuesYaml, force, fields}]`) |

The Bundles view has the upload button (file picker) for operators with
`apps:catalog`, and filter chips for builtin, uploaded and repository bundles.

## Installing a bundle

In a cluster's **Apps** tab the Bundles section starts a guided install:

1. Pick a bundle - a wizard opens the normal install dialog for the first
   app in the resolved order (fields, values and structure preview included).
2. **Next** stores that app's form and opens the next one; **Previous**
   reopens an earlier step with its saved form; **Finish** on the last app
   starts the install.
3. Entries with alternatives (`gitlab|gitea`) open a chooser first, with the
   already-installed candidate marked.
4. Already-installed apps are skipped.

The installs run as one **server-side job** (`bundle-install`), one app at a
time: each Helm release must become ready (its workloads, e.g. the ingress
admission webhook) before the next app starts. Because it is a server job it
keeps running - and the progress stays visible - when you leave the Apps tab
or the cluster page, survive a reload, and appear in the Jobs view. The
progress bar on the cluster page shows the percent and stage, turns red on
failure and disappears when done; Cancel cancels the job. Manifest and
kustomize apps are supported too (they are applied directly, without the
Helm readiness gate).

## Built-in bundles

`base`, `observability`, `gitops`, `security`, `secrets`, `storage`,
`data`, `messaging`, `service-mesh`, `homelab`, `autoscaling`, `gpu`,
`gpu-sharing`, `backup`, `identity`, `policy`, `dev-platform`, `full`. See
`scripts/bundles/bundles.yaml` for their definitions - each one is a single
concern, and `full` extends every workload bundle (the GPU bundles are
hardware-specific and installed separately).
