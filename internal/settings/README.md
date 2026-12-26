# settings

`github.com/goharbormaster/harbormaster/internal/settings`

Persisted settings model and store. One Settings document (server/logging, storage, auth, OIDC, LDAP, local user, repositories, drydock plugin settings, autoscaler defaults, metrics (`historyRetentionDays`), networks (`autoCreateZones`, `ptrRecords`, `dnsAddr`, `externalDnsToken`), sessions (optional Redis), barrelmen, app repositories, updates, Pluto/Trivy, job retention) lives either in `<data-dir>/settings.json` (0600) or the SQL `hm_settings` table, selected by the bootstrap DSN. Handles secret redaction (sentinel on read) and merge-preserve on save, section validation, and mapping sections into `config.Config` (`Apply*` methods) for live-apply.

Package documentation:

```go
Package settings persists operator-editable HarborMaster settings
(categorized: server, storage, auth/RBAC, OIDC, LDAP) to settings.json
in the data directory. At startup the file overrides environment/flag
config; at runtime the Settings UI (backend/settings.go) can update it,
applying auth/OIDC/RBAC/LDAP/log-level changes live and flagging
address/store changes as restart-required.

Deliberately NOT stored here: the local login password and the bearer
token (env-only credentials — a settings file must never become a
credential store). The OIDC client secret and the LDAP bind password
ARE stored (0600 file) because the UI manages those provider
registrations; both are redacted in API responses and treated as
write-only there.
```

## Exported API

**Types:** `ServerSettings`, `StorageSettings`, `AuthSettings`, `OIDCSettings`, `UpdatesSettings`, `PlutoSettings`, `TrivySettings`, `NodeAutoscalerSettings`, `MetricsSettings`, `NetworksSettings`, `SessionsSettings`, `BarrelmenSettings`, `AppRepositorySetting`, `LDAPSettings`, `HelmRepoSetting`, `RepositoriesSettings`, `Settings`, `LocalUserSettings`, `Store`, `FileStore`, `SQLStore`

**Constants and variables:** `FileName`, `CurrentVersion`, `RedactedSecret`

**Functions:** `Default`, `FromConfig`, `Path`, `Load`, `Save`, `ApplyNetworks`, `AutoCreateZones`, `PTRRecordsEnabled`, `ApplySessions`, `ValidateSessions`, `OpenStore`

**Methods:** `ToModel`, `Redacted`, `MergeSecretFrom`, `ApplyServerStorage`, `ApplyJobsRetention`, `ApplyLogLevel`, `ApplyAuth`, `ApplyOIDC`, `ApplyLDAP`, `ApplyUpdates`, `ValidateUpdates`, `ApplyPluto`, `ValidatePluto`, `ApplyTrivy`, `ValidateTrivy`, `ApplyNodeAutoscaler`, `ValidateNodeAutoscaler`, `ApplyMetrics`, `ValidateBarrelmen`, `ApplyBarrelmen`, `ApplyAppRepositories`, `ValidateAppRepositories`, `ApplyRepositories`, `ApplyPlugins`, `ApplyLocalUser`, `ValidateLocalUser`, `ApplyToConfig`, `Load`, `Save`, `Close`, `SQL`

## Notes

- The settings store opens its own small pool in SQL mode; entity stores share `storage.Backend`.
