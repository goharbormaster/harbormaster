# k8s

`github.com/goharbormaster/harbormaster/internal/k8s`

Kubernetes API access through a cluster kubeconfig: cluster/node/pod inspection, generic resource listing (Lens-style Resources tab), installed Helm release inventory, scale-signal collection for the node autoscaler, and pinned placeholder Pods (`spec.nodeName`) used as demand signals. Also recognizes legacy placeholder artifacts so they never inflate demand.

## Exported API

**Types:** `ScaleSignals`, `Client`, `APIResourceInfo`, `NodeDetail`, `ClusterOverview`, `ObjectItem`, `WorkloadLogsResult`, `ClusterMetrics`

**Constants and variables:** `InClusterKubeconfigPath`, `NodePlaceholderManagedByLabel`, `NodePlaceholderClusterIDLabel`, `NodePlaceholderRoleLabel`

**Functions:** `Connect`, `IsInClusterPath`, `ConnectFromKubeconfig`, `ConnectFromBytes`, `NodePlaceholderNamespace`, `LegacyPlaceholderNamespace`, `NodePlaceholderPodName`, `IsNodePlaceholderPod`, `NodePlaceholderPod`, `GenerateNodeNames`, `NodesAllReady`

**Methods:** `Write`, `Info`, `Inspect`, `InspectLight`, `GetWorkloadLogs`, `GetPodLogs`, `EnsureNodePlaceholderNamespace`, `EnsureNodePlaceholder`, `DeleteNodePlaceholder`, `ListNodePlaceholders`, `CollectScaleSignals`, `CordonNode`, `UncordonNode`, `DrainNode`, `AllNodesReady`, `ListDynamicResources`, `ListAllKindsResources`, `UpdateDynamicResource`, `DeleteDynamicResource`

## Notes

- In-cluster config (ServiceAccount) is supported for HarborMaster managing its own cluster.
