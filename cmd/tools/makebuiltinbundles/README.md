# makebuiltinbundles

`github.com/goharbormaster/harbormaster/cmd/tools/makebuiltinbundles`

Generates the built-in app bundles under `bundles/builtin` from the single source `scripts/bundles/bundles.yaml` (one directory per bundle with `bundle.yaml` and, when the definition has a readme, `README.md`).

## Usage

```bash
go run ./cmd/tools/makebuiltinbundles          # generate bundles/builtin
go run ./cmd/tools/makebuiltinbundles -check   # verify against disk (exit 1 on drift)
```

Or through the wrappers / Makefile:

```bash
make bundles
scripts/make_builtin_bundles.sh -check
./scripts/make_builtin_bundles.ps1 -Check
```

## Notes

- The generated `/bundles/` tree is gitignored; first server start seeds it into the data dir (`<data-dir>/bundles/builtin`). Operator-provided bundles can be dropped as `<data-dir>/bundles/<name>.yaml` (the `bundles:` envelope or a single bundle object).
- `-check` also flags stale bundle directories (the generator does not prune).
- `extends` chains are resolved by the server, not the generator: the generated `bundle.yaml` keeps the raw definition. At resolution an extending bundle's own apps are ordered after the last inherited order number (`max(inherited) + order`), and duplicate apps keep their first position.
- New entries start from `scripts/bundle_template.yaml`.
