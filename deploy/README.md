# Deploying HarborMaster

Three deployment modes, all running the same binary/config model
(flags + `HARBORMASTER_*` env + optional persisted settings on the
selected store — `settings.json` in the data directory by default,
or SQL tables when `config.storeDSN` is a `postgres://`/`mysql://`
DSN; see the root `README.md` and `docs/security.md`):

| Mode | Best for |
|---|---|
| Linux binary + systemd | Bare-metal/VM hosts you administer (`systemd/`) |
| Docker Compose | Quick standalone instance (`standalone/`) |
| Helm chart | Inside Kubernetes, optionally managing its own cluster (`helm/`) |

All modes need at least one authentication method for non-loopback
binds: a bearer token (`HARBORMASTER_TOKEN`), a local login
(`HARBORMASTER_AUTH_USERNAME`/`_PASSWORD`), and/or an external OIDC
provider. Drydock plugin binaries live under
`<data-dir>/plugins/drydocks/<os>/<arch>/` in every mode (bundled
reference plugins are built into the Docker image / release tarball;
community plugins are dropped in or uploaded via the Drydocks UI).

## 1. Linux binary + systemd

```bash
# Build (or take the release binary + plugins tarball)
go build -trimpath -o harbormaster ./cmd/harbormaster
go run ./cmd/tools/buildplugins          # -> plugins/drydocks/<os>/<arch>/*.hdp

# Install layout
sudo useradd --system --home-dir /var/lib/harbormaster harbormaster
sudo install -d -o harbormaster -g harbormaster /opt/harbormaster /var/lib/harbormaster /etc/harbormaster
sudo cp harbormaster /opt/harbormaster/
sudo cp -r apps /var/lib/harbormaster/
sudo cp -r bundles /var/lib/harbormaster/
sudo mkdir -p /var/lib/harbormaster/plugins
sudo cp -r plugins/drydocks /var/lib/harbormaster/plugins/
sudo cp deploy/systemd/harbormaster.env.example /etc/harbormaster/harbormaster.env
sudoedit /etc/harbormaster/harbormaster.env   # set secrets, chmod 0600
sudo cp deploy/systemd/harbormaster.service /etc/systemd/system/
sudo systemctl daemon-reload && sudo systemctl enable --now harbormaster
```

The unit binds `127.0.0.1:8080`. For anything beyond loopback either
put a TLS reverse proxy in front, or serve HTTPS directly with
`--tls-cert`/`--tls-key` (or `HARBORMASTER_TLS_CERT_FILE` /
`HARBORMASTER_TLS_KEY_FILE`): with TLS configured the default port is
`8443` (an address still on 8080 moves over). Certificates can also be
viewed and imported later in Settings → Server & Logging (applies on
restart). App installs shell out to `helm`/`kubectl`;
install them on the host too if you use those features. Binding the
embedded DNS (53) or the app ingress relay (80/443) needs
`CAP_NET_BIND_SERVICE`: uncomment `AmbientCapabilities` in the unit and
set `HARBORMASTER_DNS_ADDR`/`HARBORMASTER_INGRESS_ADDR` in the env file.

## 2. Docker Compose (standalone)

```bash
cd deploy/standalone
cp .env.example .env        # fill in secrets
docker compose up -d --build
# UI on http://127.0.0.1:8080, data in the harbormaster-data volume,
# community plugins staged under ./plugins/drydocks/<os>/<arch>/
```

For HTTPS instead, set `HARBORMASTER_TLS_CERT_FILE` /
`HARBORMASTER_TLS_KEY_FILE` to mounted PEM files and publish port 8443
(see `demos/tls/` for a working example with a generated `.certs/`
pair). For the embedded DNS server and the app ingress relay, set
`HARBORMASTER_DNS_ADDR` / `HARBORMASTER_INGRESS_ADDR` (plus the allow
list, upstreams and TLS pair) in `.env` and publish the matching ports
in `docker-compose.yml`; `demos/dns/` is a runnable DNS example.

The image (`deploy/docker/Dockerfile`) bundles kubectl + helm
(SHA-256-verified downloads), Pluto, Trivy, `virsh` (for the libvirt
drydock), the `kubelogin`/`aws-iam-authenticator` exec credential
plugins, and the reference drydock plugins for the target platform.
The published image is `ghcr.io/goharbormaster/harbormaster:<version>`
(multi-arch, pushed by `.github/workflows/docker.yml`).

## 3. Helm chart (in Kubernetes)

```bash
helm install harbormaster deploy/helm/harbormaster -n harbormaster --create-namespace \
  --set secrets.authToken="$(openssl rand -hex 24)" \
  --set ingress.enabled=true \
  --set ingress.hosts[0].host=harbormaster.example.com
```

Key values: `config.*` (non-secret env config incl. OIDC, LDAP, and
repository settings), `secrets.*` / `existingSecret` (credentials,
incl. `ldapBindPassword`), `settings`
(raw `settings.json` map mounted into the data dir — incl. per-plugin
settings under `plugins.<name>`; with a SQL `config.storeDSN` it seeds
an empty `hm_settings` table once on first start), `persistence`
(data PVC), `ingress.*` (TLS terminates at the ingress:
`ingress.tls`), `dns.*` (embedded DNS server + Service ports),
`ingressRelay.*` (app ingress relay ports and TLS pair), and
`rbac.manageOwnCluster`.

**Initial admin:** with no `secrets.authPassword`/`authUsername` and
no `existingSecret`, the chart generates a random admin password
into a `<release>-initial-admin-secret` Secret (reused across
upgrades) and the pod logs in with `admin.username` (default
`admin`). Fetch it after install:

```bash
kubectl -n harbormaster get secret harbormaster-initial-admin-secret \
  -o jsonpath='{.data.password}' | base64 -d
```

Set `--set secrets.authPassword=…` (+ optionally
`--set secrets.authUsername=…`) to pin your own instead, or
`--set admin.generatePassword=false` to disable generation
(e.g. OIDC-only deployments).

### Managing the cluster it runs in (in-cluster mode)

With `rbac.manageOwnCluster=true` (**opt-in, off by default**), the
chart creates a ClusterRole/Binding granting HarborMaster's
ServiceAccount broad management rights over the resources HarborMaster
manages (workloads, nodes, RBAC, CRDs, …). The full `*/*` wildcard
(cluster-admin) additionally requires `rbac.fullClusterAdmin=true` —
only enable when HarborMaster should manage its host cluster.
Register the host
cluster with the special kubeconfig value `incluster` (no kubeconfig
file needed; the pod's ServiceAccount token is used):

```bash
TOKEN=...  # bearer token (admin group)
curl -H "Authorization: Bearer $TOKEN" -H 'Content-Type: application/json' \
  -d '{"name":"incluster","kubeconfig":"incluster"}' \
  http://<harbormaster-host>/api/clusters/import
```

From then on the Web UI/API can inspect the host cluster, browse
resources, and install/uninstall apps into it with the ServiceAccount's
permissions. External clusters keep working via pasted kubeconfigs, and
VM provisioning via drydock plugins (SSH) works as usual.
