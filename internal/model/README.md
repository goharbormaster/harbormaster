# model

`github.com/goharbormaster/harbormaster/internal/model`

Core domain model shared by every layer: cluster records and configuration (pools, provisioning incl. CNI/CRI/SSH, node autoscaler, OIDC, webhook auth, Bilge `GarbageCollectorConfig`/`GarbageRule`), `PluginConfig` (aliased to the SDK type), barrelman scope config and routing rules, domains, bare-metal hosts, job records and alerts, network pools + DNS zones/records (forward and PTR validation, serials, pool allocation helpers), app bundles (`AppBundle`, `BundleApp`), metric samples (`MetricSample`), Quartermaster entries (`QuartermasterEntry` and kinds), blueprints, sessions, ID generation, defaults, and shared validation such as `NormalizeExistingNodes` (used identically by the deploy API and as-code validation).

## Exported API

**Types:** `BarrelmanScopeConfig`, `BarrelmanRule`, `NodeRole`, `ClusterStatus`, `Node`, `BareMetalHost`, `NodePoolConfig`, `ClusterProvisionConfig`, `AppRepositoryConfig`, `NodeAutoscalerConfig`, `ClusterOIDCConfig`, `ClusterWebhookConfig`, `ClusterConfig`, `ClusterRecord`, `Domain`, `APIToken`, `JobRecord`, `JobFilter`, `UserAccount`, `UserGroup`, `NetworkPool`, `DNSZone`, `DNSRecord`, `PoolAddressUse`, `PoolUsage`, `GarbageCollectorConfig`, `GarbageRule`, `AppBundle`, `BundleApp`, `MetricSample`, `QuartermasterEntry`, `ClusterBlueprint`, `AppBlueprint`, `Session`

**Constants and variables:** `BarrelmanScopeGlobal`, `BarrelmanScopeDomain`, `BarrelmanScopeCluster`, `NodeRoleControlPlane`, `NodeRoleWorker`, `NodeRoleLB`, `ClusterStatusRegistered`, `ClusterStatusProvisioning`, `ClusterStatusReady`, `ClusterStatusRunning`, `ClusterStatusStopped`, `ClusterStatusDegraded`, `ClusterStatusCleaned`, `ClusterStatusReconfiguring`, `ClusterStatusDestroying`, `ClusterStatusFailed`, `ClusterStatusUnknown`, `DefaultPodCIDR`, `DefaultKubernetesVersion`, `DefaultCNI`, `DefaultCRI`, `DefaultNetInterface`, `NodeOriginVM`, `NodeOriginBareMetal`, `BareMetalStateFree`, `BareMetalStateReserved`, `BareMetalStateInUse`, `BareMetalStateMaintenance`, `BareMetalStateError`, `DefaultAutoscalerPendingThresholdMinutes`, `DefaultAutoscalerCooldownMinutes`, `DefaultAutoscalerScaleDownUtilPercent`, `DefaultAutoscalerScaleUpUtilPercent`, `DefaultOIDCUsernameClaim`, `DefaultOIDCGroupsClaim`, `PowerStateOn`, `PowerStateOff`, `PowerStateUnknown`, `PerNodeTargetNetwork`, `PerNodeTargetDisk`, `DiskLayoutDefault`, `DiskLayoutCustom`, `DiskManagerLVM`, `DiskManagerParted`, `DrydockPluginName`, `AlerterPluginName`, `DrydockBinaryExt`, `BarrelmanBinaryExt`

**Functions:** `IsInspectable`, `ValidateClusterName`, `GenerateClusterID`, `ShortClusterID`, `NormalizeExistingNodes`, `LoadClusterConfig`, `DefaultClusterConfig`, `ParseKubernetesVersion`, `CompareKubernetesVersions`, `ValidateNetworkPool`, `PoolsOverlap`, `PoolContains`, `PoolCapacity`, `UsedPoolAddresses`, `ComputePoolUsage`, `NextFreeAddress`, `ValidateDNSRecord`, `NormalizeDNSDomain`, `InitialSerial`, `NextSerial`, `IsSystemQuartermasterKind`, `ValidUserQuartermasterKind`, `CloneQuartermasterEntry`, `ValidateClusterDomain`

**Methods:** `IsEmpty`, `Clone`, `EffectiveName`, `PendingThreshold`, `Cooldown`, `ScaleDownUtilization`, `ScaleUpUtilization`, `Validate`, `ApplyDefaults`, `ValidateForProvision`

## Notes

- This package is types and pure helpers only — no I/O, no HTTP.
