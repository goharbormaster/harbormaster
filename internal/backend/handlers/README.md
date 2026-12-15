# handlers

`github.com/goharbormaster/harbormaster/internal/backend/handlers`

HTTP handlers behind the route table: clusters (deploy/import/register, settings patch, power, nodes, bare-metal inventory), background job runners that glue the provisioner, drydocks and apps manager together, app catalog/install/update endpoints, drydock and barrelman plugin CRUD with launch-and-validate installs, scoped barrelman configuration and test sends, domains (inspection, membership resolution, settings editing), auth (login, OIDC callback/broker, webhook TokenReview), updates/vulnerability tabs, and the static SPA/favicon/i18n/docs asset serving. Also owns graceful `Close` (drains loops before closing stores).

## Exported API

**Types:** `UpdateDomainRequest`, `ClusterMetricInfo`, `PluginMetricInfo`, `JobActionStateKey`, `JobDurationSample`, `BarrelmanDeliveryMetric`, `MetricsSnapshot`, `AddNodeRequest`, `Server`, `ImportClusterRequest`, `UpdateClusterSettingsRequest`, `QuickClusterSummary`, `ClusterPowerResponse`

**Functions:** `CollectNodes`, `ParseAndExtractEndpointHost`, `ExtractEndpointHostFromKubeconfig`, `NewServer`, `NewServerWithBackend`

**Methods:** `HandleGetAppRepositoryStatuses`, `HandleSyncAppRepositories`, `HandleListApps`, `HandleUploadApp`, `HandleInstallApp`, `HandleDeleteApp`, `HandleListBareMetalHosts`, `HandleCreateBareMetalHost`, `HandleUpdateBareMetalHost`, `HandleDeleteBareMetalHost`, `HandleAddBaremetalNode`, `SetBarrelmenConfig`, `DispatchAlert`, `HandleListBarrelmen`, `HandleInstallBarrelman`, `HandleRemoveBarrelman`, `HandleTestBarrelman`, `HandleGetClusterBarrelmen`, `HandlePutClusterBarrelmen`, `HandleTestClusterBarrelman`, `HandleGetDomainBarrelmen`, `HandlePutDomainBarrelmen`, `HandleTestDomainBarrelman`, `HandleListClusterApps`, `HandleClusterAppStatus`, `HandleCancelClusterAppJob`, `HandleUninstallClusterApp`, `HandleListClusterAppLinks`, `HandleListManifestApps`, `HandleUninstallApp`, `HandleInspectCluster`, `HandleListK8sResources`, `HandleListAllK8sKindsResources`, `HandleDeleteK8sResource`, `HandleUpdateK8sResource`, `HandleGetPodLogs`, `HandleGetResourceLogs`, `HandleNodeAction`, `HandleStartCluster`, `HandleStopCluster`, `HandleClusterPower`, `HandleClusterUpdatesOverview`, `HandlePlutoScan`, `HandleUpdateClusterApp`, `HandleUpgradeClusterK8s`, `HandleGetClusterVulnerabilities`, `HandleSetVulnAutoScan`, `HandleStartClusterVulnScan`, `HandleDefaults`, `HandleListClusters`, `HandleRegisterCluster`, `HandleImportCluster`, `FindClusterByWebhookSecret`, `ClusterRecordByRef`, `EnsureClusterWebhookSecret`, `HandleDeploy`, `HandleDeployByName`, `HandleCleanCluster`, `HandleDeleteCluster`, `HandleQuickInspect` (+59 more)

## Notes

- Secrets are write-only over the API: responses are redacted, and empty/sentinel submissions preserve stored values.
- Cluster status surfaced to clients includes computed `effectiveStatus` (node readiness + running jobs), never persisted.
