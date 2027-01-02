# Backups

HarborMaster does not run its own backup engine. It drives
[Velero](https://velero.io/) inside a managed cluster: the Backups tab
lists Velero backups, starts on-demand or scheduled backups, and opens
a restore dialog. Velero and its object storage stay yours to install
and configure.

## Prerequisites

Install Velero in the cluster (Apps tab, or your own Helm values) with
a `BackupStorageLocation` that is available. HarborMaster reads the
storage location status but never handles the bucket or credentials -
those live in the Velero install values.

The catalog's Velero entry requires MinIO (auto-installed first) and
defaults to it (`http://minio.minio.svc.cluster.local:9000`, bucket
`velero`, `admin` / `Mn9!oS4$kR2x`), enables the AWS plugin, uses
file-system volume backups through the node agent, and lets you edit
the endpoint, bucket, region and keys in the install dialog.

If Velero is not installed, or has no `BackupStorageLocation`,
the Backups tab says so and points at the Apps tab.

## Backups tab

- Lists backups with phase, item counts, errors/warnings, start time
  and expiry, plus storage location health.
- **Backup now** creates a Velero `Backup` CR labeled by
  HarborMaster and tracks it as a per-cluster job. The retention
  selector sets the backup TTL (1, 7, 30, 90 or 365 days; 30 days is
  Velero's default). Cancelling the job stops tracking; Velero keeps
  running.
- **Auto-backup** saves a per-cluster cadence (off, 30m, 1h, 6h,
  24h). A background ticker starts a backup when the last one it
  started is older than the interval. The cadence is stored on the
  cluster record; the last-run marker is in memory only, so a restart
  may start one extra backup.
- **Restore** on a completed (or partially failed) backup creates a
  Velero `Restore` CR in the same cluster. You can limit it to
  comma-separated namespaces and optionally include persistent
  volumes. Restores are tracked jobs too; cancelling stops tracking
  only.
- **Delete** removes a backup (after a confirmation). The `Backup` CR
  is deleted, and Velero then removes the backup's stored data, so the
  bucket space is freed too.

Backups list with `resources:read`; starting a backup, changing the
schedule, restoring and deleting need `resources:write`.

## API

| Method | Path | Permission |
| --- | --- | --- |
| `GET` | `/api/clusters/{id}/backups` | `resources:read` |
| `GET` | `/api/clusters/{id}/backups/{name}/contents` | `resources:read` |
| `POST` | `/api/clusters/{id}/backups` | `resources:write` |
| `DELETE` | `/api/clusters/{id}/backups/{name}` | `resources:write` |
| `POST` | `/api/clusters/{id}/backups/schedule` | `resources:write` |
| `POST` | `/api/clusters/{id}/restores` | `resources:write` |

`{id}` accepts a cluster ID or unique name. The delete and contents
calls accept an optional `namespace` query (defaults to Velero's
namespace). The contents call streams the stored backup through a
Velero `DownloadRequest` (so HarborMaster never holds bucket
credentials) and returns the items aggregated per kind with per-namespace
counts, plus the error/warning lines from the backup log. The restore
body needs `backupName` and accepts optional `includedNamespaces` (array)
and `restorePVs` (bool).

## As code

`harbor.yaml` exports and applies the auto-backup cadence per cluster:

```yaml
clusters:
  - name: edge-01
    backup:
      intervalMinutes: 60   # 0 off; 30, 60, 360 or 1440
```

`export` writes the section only when a cadence is set, `plan` reports
`backup interval differs`, and `apply` calls the schedule endpoint when
the value changes. Restores and individual backups are not part of the
fleet spec.

## Limits

- Restore targets the same cluster only. Cross-cluster restore is the
  hook for the planned cluster-migration flow, not part of this
  release.
- HarborMaster does not create Velero `Schedule` objects; scheduling
  is done by the HarborMaster ticker.
- Backup storage location and credentials are managed in the Velero
  installation, not in HarborMaster.
