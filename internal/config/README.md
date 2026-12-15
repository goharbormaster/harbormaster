# config

`github.com/goharbormaster/harbormaster/internal/config`

Runtime configuration: defaults from flags and `HARBORMASTER_*` environment, persisted settings overlay, derived data-dir paths (`AppsDir`, `KubeconfigsDir`, `DrydocksDir`, `BarrelmenDir` recomputed from `DataDir` on every `Normalize`), and validation for auth, OIDC, LDAP and cluster provisioning inputs.

Package documentation:

```go
Package config provides the single, resolved runtime configuration for
HarborMaster. Historically paths (apps/, kubeconfigs/, plugins/, the
cluster store) were scattered as CWD-relative constants across packages;
now cmd resolves one Config from flags + environment and every layer
receives the derived paths from it.
```

## Exported API

**Types:** `Config`

**Constants and variables:** `DefaultAddr`, `DefaultAPIURL`, `DefaultStoreDSN`, `DefaultLogLevel`, `DefaultJobsRetentionDays`, `DefaultUpdateCheckIntervalMinutes`

**Functions:** `Default`, `FromEnv`, `ValidUpdateCheckInterval`, `ResolveStoreDSN`

**Methods:** `Normalize`, `OIDCEnabled`, `LDAPURLs`, `LDAPEnabled`, `ValidateLDAP`, `ValidateOIDC`, `AuthEnabled`, `IsLoopbackAddr`

## Notes

- Store DSN resolution is centralized here: flag/env bootstrap locates settings, then the selected entity store.
