# scripts

Thin wrappers and source-of-truth YAML files for generated project assets. The real implementations are Go tools under `cmd/tools/`, so the shell and PowerShell wrappers do exactly the same thing.

## Contents

| File | Purpose |
|---|---|
| `apps/apps.yaml` | **Builtin app catalog source of truth** (82 apps; submodule `goharbormaster/apps`). Generates `apps/builtin/**` |
| `apps/app_template.yaml` | Fully commented starting point for a new app catalog entry |
| `bundles/bundles.yaml` | **Builtin app bundles source of truth** (18 bundles: base, observability, gitops, security, secrets, storage, data, messaging, service-mesh, homelab, autoscaling, gpu, gpu-sharing, backup, identity, policy, dev-platform, full; submodule `goharbormaster/bundles`) |
| `bundles/bundle_template.yaml` | Commented starting point for a new bundle entry |
| `make_builtin_apps.sh` / `.ps1` | Wrappers for `go run ./cmd/tools/makebuiltinapps` (`-input`, `-offline`, `-check`) |
| `make_builtin_bundles.sh` / `.ps1` | Wrappers for `go run ./cmd/tools/makebuiltinbundles` (`-input`, `-check`) |
| `build_plugins.sh` / `.ps1` | Wrappers for `go run ./cmd/tools/buildplugins` |

## Usage

```bash
make apps       # or ./scripts/make_builtin_apps.sh        (Windows: scripts\make_builtin_apps.ps1)
make bundles    # or ./scripts/make_builtin_bundles.sh     (Windows: scripts\make_builtin_bundles.ps1)
make plugins    # or ./scripts/build_plugins.sh            (Windows: scripts\build_plugins.ps1)
```

Both generated trees (`apps/`, `bundles/`) are gitignored build output: edit only the YAML sources, never the generated trees. `-check` verifies the tree matches the YAML (and that builtin bundles resolve, including `extends` ordering and `a|b` alternatives). The server seeds `apps/builtin` and `bundles/builtin` into the data directory on first start when missing.

See [docs/apps-structure.md](../docs/apps-structure.md) and [docs/bundles.md](../docs/bundles.md).
