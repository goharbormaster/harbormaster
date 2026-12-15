# provisioner

`github.com/goharbormaster/harbormaster/internal/provisioner`

Node provisioning over SSH: prepares nodes (packages, container runtime install from the selected catalog CRI app, per-disk layouts — Default LVM root fill or Custom LVM/parted mount points, idempotent and POSIX `sh`), bootstraps control planes and joins workers with kubeadm + kube-vip + the selected CNI, performs stepwise in-place Kubernetes upgrades (with kubelet version verification and one retry), and fetches the admin kubeconfig.

## Exported API

**Functions:** `CleanKubernetesNode`, `JoinNodeToCluster`, `DeployCluster`, `ValidateK8sUpgradeTarget`, `UpgradeCluster`

**Methods:** `Run`, `Wait`

## Notes

- Guest scripts are idempotent: re-runs reclaim already-prepared disks and verify instead of demanding fresh ones.
