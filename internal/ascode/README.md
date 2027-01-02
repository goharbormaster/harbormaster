# ascode

`github.com/goharbormaster/harbormaster/internal/ascode`

HarborMaster-as-Code: the `harbor.yaml` fleet spec shared by `export`, `plan`, `validate` and `apply`. Strict YAML loading (unknown fields are errors), internal-consistency and secret-hygiene validation (secrets only as `${ENV}` references, plaintext rejected), client-side env expansion, redaction to field-named env refs, building a canonical spec from live API state, and the plan diff engine classifying objects as create/update/noop/blocked/removed-from-file.

Package documentation:

```go
Package ascode implements HarborMaster-as-Code: the harbor.yaml
fleet spec (load/validate/env-expansion), redacted export of live
state, and the plan diff engine. It is client-side only — apply
reuses the same spec types.
```

## Exported API

**Types:** `FleetSpec`, `SettingsSpec`, `GlobalAutoscalerSpec`, `AppRepositorySpec`, `UpdatesSpec`, `ToolSpec`, `DomainSpec`, `PoolSpec`, `PoolsSpec`, `ExistingNodeSpec`, `ProvisionSpec`, `AutoscalerSpec`, `OidcSpec`, `WebhookSpec`, `BackupSpec`, `ClusterSpec`, `AppSpec`, `LiveDomain`, `LiveApp`, `LiveSettings`, `LiveData`, `PlanEntry`, `PlanResult`

**Constants and variables:** `ActionCreate`, `ActionUpdate`, `ActionNoop`, `ActionBlocked`, `ActionRemoved`

**Functions:** `LoadSpec`, `Marshal`, `Normalize`, `IsEnvRef`, `EnvRefName`, `SecretLikeKey`, `RedactSecrets`, `ExpandEnv`, `Validate`, `BuildExport`, `RedactURLPassword`, `Plan`

## Notes

- Pure/client-side: this package never talks to a server; callers fetch live state and feed it in via `LiveData`.
- Identity rule (D1): cluster `name` unique per file, optional `id` pin; structural changes (platform, pools, node source) are always `blocked`, never applied.
