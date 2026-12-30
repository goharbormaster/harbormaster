# Examples

Copy-and-edit starting points. (Environment-file examples for
deployment live next to their deployment mode instead:
`deploy/standalone/.env.example`,
`deploy/systemd/harbormaster.env.example`.)

| File | Purpose |
|---|---|
| [`cluster.example.yaml`](cluster.example.yaml) | Bare `ClusterConfig` for `harbormaster cluster create -f` (strict-parsed by `model.LoadClusterConfig`; kept valid by `internal/model/cluster_example_test.go`). |
| [`cluster.ha.example.yaml`](cluster.ha.example.yaml) | HA variant: 3 control planes + VIP, 3 workers with custom-layout disks and network params, LB, CRI-O, Calico, OIDC/webhook, autoscaler. |
| [`cluster.gpu.example.yaml`](cluster.gpu.example.yaml) | GPU variant: 2 GPUs per worker node, NVIDIA vendor operator install, untainted workers. See [`docs/gpu.md`](../docs/gpu.md). |
| [`harbor.example.yaml`](harbor.example.yaml) | HarborMaster-as-Code fleet spec - `validate` / `plan` / `apply` starting point. See [`docs/as-code.md`](../docs/as-code.md). |
| [`harbor.minimal.example.yaml`](harbor.minimal.example.yaml) | Minimal As-Code spec: one imported cluster + one app. |
| [`harbor.gpu.example.yaml`](harbor.gpu.example.yaml) | As-Code GPU fleet: worker pool with 2 GPUs per node, NVIDIA vendor operator, GPU-aware autoscaler. See [`docs/gpu.md`](../docs/gpu.md). |

All `cluster*.example.yaml` files are loaded by
`TestLoadClusterExampleYAML` (internal/model) and every
`harbor*.example.yaml` by `TestLoadHarborExamples` (internal/ascode), so a
broken example fails CI.
