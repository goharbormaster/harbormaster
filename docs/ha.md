# High availability & operations topology

HarborMaster is designed as **one active instance** with a small
footprint: one Go binary, one data directory, one selected entity
store. This page documents the supported topology honestly —
including what is *not* supported yet — so you can plan around it.

## Supported topology today

- **Single active server instance** (bare binary, systemd, Docker
  Compose, or the Helm chart with one replica). Scale the *host*,
  not replicas — see the sizing tiers in
  [README.md](../README.md#requirements) /
  [INSTALL.md](../INSTALL.md).
- **State** lives in the selected store (`HARBORMASTER_STORE` /
  `--store`): JSON files in/near the data directory by default, or
  PostgreSQL/MySQL tables (settings included) for larger fleets.
  The data directory additionally holds `kubeconfigs/`, `plugins/`,
  `avatars/`, cloned app repositories, seeded builtin bundles
  (`bundles/builtin/`) and the legacy `credentials/` directory (only
  imported once — OIDC broker credentials and the webhook signing key are
  Quartermaster system records in the entity store since 1.2).
- **Sessions persist; running jobs do not:** login sessions are
  stored in the selected entity store (or an optional Redis when
  `HARBORMASTER_REDIS_URL` is set), so restarts and upgrades keep
  users signed in, while *running* jobs live in process memory: a
  job that was running at shutdown is marked `failed` on the next
  start (its persisted record says so explicitly). Completed job
  history, clusters, users, settings, the Quartermaster vault and
  stored metric samples — everything in the store — survives untouched.
  Metric-history samples (`metric-samples.json` / `metric_samples`
  table) and Quartermaster system records (OIDC refresh tokens,
  webhook secrets, the signing key) are shared-store data, so they are
  safe across restarts and replicas; the single-instance limitation now
  applies to running jobs (including `garbage-collect` and
  `bundle-install`) and live loops only.

## Not supported (yet)

- **Two instances sharing one JSON data directory** — no file
  locking; concurrent writers can corrupt state. Never do this.
- **Two instances sharing one SQL store** — the store itself is
  safe, but sessions and running jobs are per-process, so the two
  instances would silently diverge (logins and job control only
  work on the instance that owns them). The Helm chart refuses
  `replicas > 1` with autoscaling for this reason.
- Active-passive failover and active-active multi-replica mode are
  not supported — see [ROADMAP.md](../ROADMAP.md). They would require
  leader election and a shared running-job registry first (sessions,
  metric samples and the Quartermaster vault already live in the shared
  store).

## Backup & restore

1. **Stop the server** (or take a filesystem-consistent snapshot
   while stopped). Live-copying a JSON store or a SQLite-style file
   set can capture a torn write; a database dump (`pg_dump` /
   `mysqldump`) taken online is consistent for the SQL store.
2. **Back up together:** the store (data directory JSON files *or*
   a DB dump) **and** the data directory contents **and** the
   Quartermaster key (`HARBORMASTER_QUARTERMASTER_KEY` or the key file).
   The store holds the Quartermaster vault (OIDC refresh tokens,
   per-cluster webhook secrets, the webhook signing key, `qm:` entries),
   `metric_samples` / `metric-samples.json`, network pools and DNS
   zones/records; without the Quartermaster key the vault cannot be
   decrypted. `settings.json` equivalents live inside the SQL store
   when SQL is used. Losing the legacy `credentials/` files no longer
   loses the signing key or refresh tokens (they are imported once at
   startup, and `oidc.json` is renamed `oidc.json.migrated`); losing
   the store or the key loses them permanently, which is safe but
   disruptive.
3. **Protect the backup like a secret:** `settings.json` (0600),
   the entity store (Quartermaster vault, write-only provider secrets)
   and the Quartermaster key.
4. **Restore:** unpack onto a fresh host with the same (or newer)
   HarborMaster version, point `--store`/`--data-dir` at the
   restored state, start the server, and verify `/healthz` plus a
   login. Expect all sessions to be gone and any at-shutdown
   running job to read `failed`.

## Putting it behind a proxy

Terminate TLS at your reverse proxy and run HarborMaster on
loopback behind it (the Compose and systemd units default to
loopback binds; `serve` refuses non-loopback binds without
authentication configured). The UI, API and `/metrics` exporter all
work unchanged behind a path-preserving proxy.

## Upgrades

State is forward-compatible within a major line: swap the binary
(or image/chart version) with the same store/data directory. The
Helm chart keeps the data PVC on uninstall by default
(`persistence.keepPolicy`), so downgrades to the previous version
restore service with the same data.
