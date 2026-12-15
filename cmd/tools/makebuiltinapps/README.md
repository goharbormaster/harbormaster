# makebuiltinapps

`github.com/goharbormaster/harbormaster/cmd/tools/makebuiltinapps`

Generates the built-in app catalog under `apps/builtin` from the single source `scripts/apps.yaml` (app definitions, logos, READMEs).

## Exported API

## Notes

- `-offline` skips logo/README downloads for hermetic builds.
- The generated `/apps/` tree is gitignored; first server start seeds it into the data dir.
