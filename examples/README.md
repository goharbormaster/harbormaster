# Examples

Copy-and-edit starting points. (Environment-file examples for
deployment live next to their deployment mode instead:
`deploy/standalone/.env.example`,
`deploy/systemd/harbormaster.env.example`.)

| File | Purpose |
|---|---|
| [`cluster.example.yaml`](cluster.example.yaml) | Bare `ClusterConfig` for `harbormaster cluster create -f` (strict-parsed by `model.LoadClusterConfig`; kept valid by `internal/model/cluster_example_test.go`). |
| [`harbor.example.yaml`](harbor.example.yaml) | HarborMaster-as-Code fleet spec — `validate` / `plan` / `apply` starting point. See [`docs/as-code.md`](../docs/as-code.md). |
