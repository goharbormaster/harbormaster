# api

`github.com/goharbormaster/harbormaster/internal/api`

HTTP client for the HarborMaster REST API, used by the CLI (and tests). Covers cluster deploy/list/delete and job-status polling, kubeconfig download, drydock/barrelman plugin management, domains, the as-code settings subset and raw settings round-trip, cluster settings patching, kubeconfig import, and app installation/listing. It also defines the wire DTO mirrors shared with the server (for example `DeployRequest`, `DomainSummary`, `ClusterSettingsRequest`, `SettingsSubset`).

## Exported API

**Types:** `JobStatus`, `DrydockInfo`, `BarrelmanInfo`, `BarrelmanTestRequest`, `DomainSummary`, `InstalledApp`, `SettingsSubset`, `GlobalAutoscalerSettings`, `AppRepositorySetting`, `UpdatesSettings`, `ToolSettings`, `DeployRequest`, `DomainCreateRequest`, `DomainUpdateRequest`, `ImportClusterRequest`, `ClusterSettingsRequest`, `InstallAppRequest`, `ClientOption`, `Client`

**Functions:** `New`, `WithHTTPClient`, `WithToken`, `WithCookie`

**Methods:** `ListClusters`, `ListClustersContext`, `CreateCluster`, `CreateClusterContext`, `DeleteCluster`, `DeleteClusterContext`, `GetStatus`, `GetStatusContext`, `GetClusterStatus`, `GetClusterStatusContext`, `DownloadKubeconfig`, `DownloadKubeconfigContext`, `ListDomains`, `ListDomainsContext`, `GetSettingsSubset`, `GetSettingsSubsetContext`, `ListClusterApps`, `ListClusterAppsContext`, `CreateDomain`, `UpdateDomain`, `ImportCluster`, `UpdateClusterSettings`, `InstallApp`, `GetSettingsRaw`, `PutSettingsRaw`, `ListDrydocks`, `ListDrydocksContext`, `UploadDrydock`, `UploadDrydockContext`, `DeleteDrydock`, `DeleteDrydockContext`, `ListBarrelmen`, `ListBarrelmenContext`, `UploadBarrelman`, `UploadBarrelmanContext`, `DeleteBarrelman`, `DeleteBarrelmanContext`, `TestBarrelman`, `TestBarrelmanContext`, `TestBarrelmanCluster`, `TestBarrelmanDomain`

## Notes

- Authenticates with a bearer token and/or session cookie; response bodies are capped (16 MiB).
- This package never imports server handlers — request types are mirrored here deliberately to avoid import cycles.
