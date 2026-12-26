# barrelmen

`github.com/goharbormaster/harbormaster/internal/barrelmen`

Barrelman (alert plugin) manager and routing engine. Configuration exists in three unique, non-inheriting scopes — global (settings), per-domain, per-cluster — each with its own enable flag, per-barrelman connection configs, Go `text/template` message templates, and routing rules (event patterns including `job.*` and action-qualified forms, severity, cluster/domain filters). Delivery goes to the built-in log sink or RPC plugins, with one retry and per-scope delivery metrics for the exporter. Also implements per-scope reminder intervals: warning/critical alerts repeat until a clearing info alert for the same cluster/family arrives (pending reminders are in-memory).

## Exported API

**Types:** `Delivery`, `Manager`, `DeliveryMetric`, `ScopeMetrics`, `SecretResolver`

**Constants and variables:** `BuiltinLogName`, `LogSchema`, `RedactedBarrelmanSecret`, `MaxReminderIntervalMinutes`

**Functions:** `NewManager`, `PluginBinaryPath`, `LoadBarrelmanSchema`, `ValidateBarrelmanFile`, `NotifyBarrelman`, `IsSecretBarrelmanKey`, `RedactBarrelmanScopeConfig`, `MergeBarrelmanScopeSecrets`, `ValidateReminderInterval`, `ValidateBarrelmanScopeConfig`, `ParseBarrelmanTemplate`, `RenderBarrelmanTemplate`

**Methods:** `DeliveryMetrics`, `ScopeMetrics`, `Close`, `SetSecretResolver`, `SetConfig`, `SetClusterScope`, `SetDomainScope`, `SetScopedConfigs`, `ClusterScopeConfig`, `DomainScopeConfig`, `GlobalConfigNames`, `Enabled`, `ConfigsForScope`, `Dispatch`, `DeliverTo`, `DeliverToScoped`, `ScopeEnabledFor`, `PendingReminders`

## Notes

- Scopes never read or rewrite each other's settings; a scope delivers only through barrelmen it configured itself.
- Channel config values written as `qm:<id>` (or declared as a `credential` field) are resolved from Quartermaster before `Notify`; the stored config keeps only the reference.
- Path confinement: the log sink cannot escape the data directory.
