# apps

`github.com/goharbormaster/harbormaster/internal/apps`

App catalog and lifecycle manager. Owns the builtin/custom/Remote-repository catalogs, Helm/Kustomize/manifest installs, updates and uninstalls (manifest apps tracked by injected `harbormaster.io/*` labels, Helm apps by release), any-of requirement auto-installation, declared app-field templating, installed-app inventory, and update availability checks. Also resolves and downloads the pinned Pluto/Trivy tool binaries (SHA-256 verified, with env kill-switches) used by scan features.

## Exported API

**Types:** `AppLink`, `PlutoScanFinding`, `PlutoScanResult`, `PlutoBinaryStatus`, `AppRepositoryStatus`, `AppFieldSchema`, `Manager`, `AppPackage`, `InstallRequest`, `InstalledManifestObject`, `UninstallRequest`, `InstalledHelmRelease`, `AppUpdate`, `VulnUsage`, `VulnImageResult`, `VulnScanResult`, `TrivyBinaryStatus`

**Constants and variables:** `AppRepoStatePending`, `AppRepoStateOK`, `AppRepoStateError`, `ErrAppRepoSyncInProgress`, `AppTypeHelm`, `AppTypeKustomize`, `AppTypeManifest`, `AppTypeCNI`, `AppTypeLB`, `AppTypeOIDC`, `AppTypeCRI`, `LabelManagedBy`, `LabelApp`, `LabelRelease`, `LabelAppVersion`, `ManagedByValue`

**Functions:** `NewManager`, `NewManagerWithJobs`, `LooksLikeVersion`, `CompareVersions`

**Methods:** `Write`, `String`, `ListAppLinks`, `ListApps`, `SaveUploadedTgz`, `SaveUploadedYamlApp`, `DeleteApp`, `GetCNIInstallScript`, `GetCRIApp`, `SetRepositories`, `InstallApp`, `InstallAppStream`, `ListInstalledHelmReleases`, `UninstallRelease`, `GetClusterJob`, `StartAsyncInstall`, `StartAsyncUpdate`, `CancelClusterJob`, `FindAppByID`, `ListInstalledManifestApps`, `UninstallManifestApp`, `SetPlutoSettings`, `PlutoStatus`, `PlutoBinaryInfo`, `DownloadPluto`, `PlutoScan`, `SetCatalogRepositories`, `AppRepositoryStatuses`, `SyncAppRepositories`, `ListAppUpdates`, `SetTrivySettings`, `TrivyStatus`, `DownloadTrivy`, `LastVulnScan`, `SetOnVulnScanComplete`, `ForgetClusterVulnResult`, `StartVulnScan`

## Notes

- Installs run as tracked background jobs through the shared jobs manager.
- Repository catalogs (git/local) are shallow-cloned under `<data-dir>/app-repos/` and deduped against builtin/custom entries.
