# k8s

`github.com/goharbormaster/harbormaster/internal/k8s`

Kubernetes API access through a cluster kubeconfig: cluster/node/pod inspection, generic resource listing (Lens-style Resources tab), installed Helm release inventory, scale-signal collection for the node autoscaler, pinned placeholder Pods (`spec.nodeName`) used as demand signals, and Bilge garbage scanning/deletion (`garbage.go`: stale pods, finished jobs, orphans, unused CRDs, unused/unbound PVCs and unbound/released/failed PVs, UID-matched deletes). Also recognizes legacy placeholder artifacts so they never inflate demand.

## Exported API

**Types:** `ScaleSignals`, `Client`, `APIResourceInfo`, `NodeDetail`, `ClusterOverview`, `ObjectItem`, `WorkloadLogsResult`, `ClusterMetrics`, `GarbageItem`, `GarbageOptions`

**Constants and variables:** `InClusterKubeconfigPath`, `NodePlaceholderManagedByLabel`, `NodePlaceholderClusterIDLabel`, `NodePlaceholderRoleLabel`, `GarbageCategoryWorkloads`, `GarbageCategoryOrphans`, `GarbageCategoryCRDs`, `GarbageCategoryVolumes`, `GarbageRiskSafe`, `KeepLabel`

**Functions:** `Connect`, `IsInClusterPath`, `ConnectFromKubeconfig`, `NodePlaceholderNamespace`, `LegacyPlaceholderNamespace`, `NodePlaceholderPodName`, `IsNodePlaceholderPod`, `NodePlaceholderPod`, `GenerateNodeNames`, `NodesAllReady`

**Methods:** `Write`, `Info`, `Inspect`, `InspectLight`, `GetWorkloadLogs`, `GetPodLogs`, `EnsureNodePlaceholderNamespace`, `EnsureNodePlaceholder`, `DeleteNodePlaceholder`, `ListNodePlaceholders`, `CollectScaleSignals`, `CordonNode`, `UncordonNode`, `DrainNode`, `AllNodesReady`, `ListDynamicResources`, `ListAllKindsResources`, `UpdateDynamicResource`, `DeleteDynamicResource`, `ScanGarbage`, `DeleteGarbage`

## Notes

- In-cluster config (ServiceAccount) is supported for HarborMaster managing its own cluster.
