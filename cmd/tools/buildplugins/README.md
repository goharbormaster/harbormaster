# buildplugins

`github.com/goharbormaster/harbormaster/cmd/tools/buildplugins`

Build tool that compiles every drydock/barrelman plugin source checkout under `src/plugins/{drydocks,barrelmen}` into `plugins/<os>/<arch>/<name>.hdp|.hbp` (plus a `<name>.md` README copy next to each binary).

## Exported API

## Notes

- Exits 0 with a warning when `src/plugins` is absent (fresh CI/Docker contexts); they create the output dir so downstream packaging steps never fail on a missing path.
- Plugin sources are gitignored own-repo checkouts; this tool never downloads code.
