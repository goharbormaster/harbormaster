# jobs

`github.com/goharbormaster/harbormaster/internal/jobs`

In-memory background job manager shared by cluster operations and app installs. Tracks running job snapshots (state, stage/progress, tail-capped logs), supports cancel by cluster or by job ID through one shared core, appends external log lines, and notifies completion hooks (terminal records flow into persisted job history and barrelman dispatch).

Package documentation:

```go
Package jobs provides the single background-job manager shared by cluster
workflows (deploy/destroy/power/clean/reconfigure) and per-cluster app
installations. It replaces two near-identical hand-rolled implementations
(handlers.ClusterJob and apps.ClusterAppJob) with one: tracked state,
progress/stage, a capped log buffer, cancellation, and snapshot polling
compatible with the existing Web UI and CLI contracts.
```

## Exported API

**Types:** `UserMeta`, `RecordHook`, `Status`, `Manager`, `Job`

**Constants and variables:** `StateIdle`, `StateRunning`, `StateCompleted`, `StateFailed`

**Functions:** `WithUser`, `UserFromContext`, `NewManager`

**Methods:** `SetLogHook`, `SetRecordHook`, `TryBegin`, `TryBeginContext`, `TryBeginForCluster`, `Snapshot`, `SnapshotAppJob`, `LookupByID`, `IsRunning`, `Len`, `Cancel`, `CancelByID`, `AppendExternalLog`, `Cluster`, `ClusterID`, `AppName`, `SetAppInfo`, `SetStage`, `SetCloser`, `Log`, `Fail`, `Complete`, `AppendExternal`

## Notes

- Running jobs do not survive a restart; persisted terminal records do (see storage layer).
