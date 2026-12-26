# makebuiltinapps

`github.com/goharbormaster/harbormaster/cmd/tools/makebuiltinapps`

Generates the built-in app catalog under `apps/builtin` from the single source `scripts/apps/apps.yaml` (app definitions, logos, READMEs).

## Exported API

## Notes

- `-offline` skips logo/README downloads for hermetic builds.
- `-apps <id,id>` (repeatable, or positional IDs) builds/checks only the named apps; with no selection every app is built. `-list` prints the available app IDs. Unknown IDs fail with an error instead of silently building nothing.
- The generated `/apps/` tree is gitignored; first server start seeds it into the data dir.
