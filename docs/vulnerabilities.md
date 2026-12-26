# Vulnerabilities: Trivy image scans

Every cluster page has a **Vulnerabilities** tab. It scans the
container images used by the cluster's pods with
[Trivy](https://github.com/aquasecurity/trivy) and reports known
vulnerabilities (CVEs) per image and severity.

Endpoints (all under `/api/clusters/{id}`): `GET /vulnerabilities`
(`resources:read`) returns the last scan; `GET
/vulnerabilities/status` returns that cluster's running scan job (idle
when none); `POST /vulnerabilities/scan` and `POST
/vulnerabilities/auto-scan` (`resources:write`) start a scan and set the
auto-scan interval.

## How a scan works

1. HarborMaster lists all pods in all namespaces and collects every
   regular and init container's image (ephemeral containers are
   not included), grouping by runtime image ID (digest) when
   available, else by spec image, so identical images scan once.
   Each unique image records every pod/container using it.
2. Each unique image is scanned on the HarborMaster server with
   `trivy image` (OS and language packages, severities
   `UNKNOWN,LOW,MEDIUM,HIGH,CRITICAL`). The first scan also
   downloads Trivy's vulnerability database into
   `<data-dir>/tools/trivy/cache/`.
3. Results are stored per cluster in `<data-dir>/vuln-results.json`,
   so they survive server restarts (reloaded lazily on first use), and
   the scan is a tracked background job (`vuln-scan`, 30m timeout).
   Scans run in parallel across clusters: the job lock is per cluster,
   so a running scan only blocks another job on that same cluster.
   Progress and per-image lines appear in the Logs tab and the Jobs
   view. Images that cannot be pulled/scanned (e.g. private registries
   without credentials on the server host) carry their error in the
   row instead of counts, without failing the scan. When the runtime
   digest is not pullable, the scan retries once with the pod's
   registry reference; images that exist only on a node report a
   short "not available in a registry" message instead of Trivy's raw
   error dump.

Scans start manually with **Scan images** (409 if another job is
running on that cluster; the button stays disabled while the selected
cluster scans, including after a page reload). Opening the tab shows
the last stored scan for the cluster, including one from before the
last restart.

## Auto-scan

The **Auto-scan interval** combobox next to the scan button
(Off / 30 minutes / 1 hour / 6 hours / 24 hours) schedules scans
per cluster: the server checks once a minute and starts a scan
when the last one is at least the interval old (clusters never
scanned are due immediately). The interval is persisted on the
cluster record and echoed back by `GET /vulnerabilities`.
Auto-scan applies only to inspectable clusters with a kubeconfig
and yields to any already-running job on that cluster (retried
next tick). Manual scans remain available at any time.

## Reading the results

The table lists one row per scanned image with the workloads
using it and vulnerability counts by severity (**Critical /
High / Medium / Low / Total**), plus a summary strip with
cluster-wide totals (including **Unknown**, and the count of
images with vulnerabilities). The severity chips at the top filter
the image table (click again to clear). Clicking an image row opens
a modal with that image's findings (severity, vulnerability ID,
package and path, installed and fixed versions); its "used by"
entries jump to the Resources tab with the workload's namespace
selected and the pod/workload pre-filled in search. Clicking a
vulnerability ID opens its detail: title, description, affected
package (including Trivy target), installed/fixed versions, CVSS
score/vector/source when present, publication and last-modified
dates, and reference links including the primary advisory link; a
`CVE-*` ID also links to its cve.org record. Long image and finding
tables scroll with sticky headers.

## Trivy binary provisioning

Trivy is resolved (in order) from:

1. an explicit binary path configured in **Settings → Trivy**
   (`trivy.binPath`), falling back to `HARBORMASTER_TRIVY_BIN`
   (a missing file at the configured path is an error, never
   silently ignored, and PATH/cache are not consulted);
2. `trivy` on the server host's `PATH`;
3. a previously downloaded copy in `<data-dir>/tools/trivy/`
   (the vulnerability DB cache lives in
   `<data-dir>/tools/trivy/cache/`);
4. **automatic download** of the latest Trivy release from GitHub
   for the server's OS/architecture (`.tar.gz` on Linux/macOS,
   `.zip` on Windows), when enabled (**Settings → Trivy**,
   `trivy.allowDownload`, default on). The download is
   SHA-256-verified against the release's `checksums.txt` and
   refused on mismatch. `HARBORMASTER_TRIVY_NO_DOWNLOAD` set to
   any value except `0`/`false`/`no` is a hard kill-switch
   disabling step 4 regardless of the settings toggle.

**Settings → Trivy** (`GET /api/trivy/status`, `settings:read`)
shows the resolved binary (version/source/path) and offers
**Download latest Trivy** (`POST /api/trivy/download`,
`drydocks:manage`); changes apply live without a restart.
Status lookup never downloads.

When no binary is available the tab says so and scans fail with
install instructions; everything else keeps working. Permissions:
`resources:read` to view results, `resources:write` to start a
scan or change the auto-scan interval. See also
[Updates](updates.md) for the sibling Pluto deprecation review
and [Security](security.md) for the permission model.
