# Cluster blueprints

Blueprints are saved, reusable cluster specifications: everything the
create-cluster form collects (drydock platform and connection, node
pools, Kubernetes version, CNI/CRI/CSI selection with their fields and
values, OIDC/webhook/autoscaler settings, per-cluster `clusterDomain`
and `ingressAddress`, Bilge `garbageCollector` settings, and an
optional app set). A blueprint is **not** a live cluster - starting a
cluster from one opens the create form prefilled for review before
anything is deployed.

## Where they live

The **Blueprints** entry in the header opens the list. It shows the
builtin starter blueprints first, then the ones saved in your installation.

Builtin starters (read-only - view, use or export them; save an editable
copy instead):

| Blueprint | Shape |
|---|---|
| Single-node starter | One control plane that also runs workloads |
| HA production | 3 control planes, 3 workers, 1 load balancer, Cilium |
| Edge / lightweight | 1 control plane + 1 worker, Calico, CRI-O |

## Creating and editing

**New blueprint** opens the editor:

- name and description,
- drydock platform (from your installed drydocks),
- Kubernetes version, cluster name/domain, pod CIDR, SSH user,
- node pools - the same editor as the create-cluster view (counts,
  CPU/RAM, disks with per-disk parameters, network interfaces),
- container network (CNI), container runtime (CRI) and storage driver
  (CSI), including their declared fields and the CSI values YAML.

Control-plane and load-balancer counts snap to the nearest preset
(`1/3/5/7/9` and `0/1/2`), so a value edited elsewhere can never leave
the picker empty.

**View** opens the same dialog read-only; **Edit** reopens it editable
(saved blueprints only).

## Using a blueprint

**Create cluster** on a blueprint card jumps to the Clusters view and
opens the create dialog prefilled with the blueprint's values. Review,
adjust, and submit - instantiation never deploys directly.

## Saving a cluster as a blueprint

In a cluster's **Settings** tab, *Save as blueprint* captures the stored
cluster configuration, platform and drydock connection under a name you
choose. Plaintext SSH passwords/keys are never stored in a blueprint:
only Quartermaster references (or empty fields to fill at create time).
App `valuesYaml`/`fields` may contain `{{ Quartermaster.<name-or-id> }}`
/ `{{ qm:<id> }}` templating, resolved server-side at install time.

## Import and export

- **Export YAML** downloads the blueprint as a `.blueprint.yaml` file.
- **Import YAML** reads a `.yaml`, `.yml` or `.json` file and creates a
  blueprint from it (invalid YAML is rejected with an error).

## Permissions and API

Access is guarded by `blueprints:read` and `blueprints:write` (grant them
to a group in Settings → Users & Groups).

| Route | Permission |
|---|---|
| `GET /api/blueprints` | blueprints:read |
| `POST /api/blueprints` | blueprints:write |
| `GET /api/blueprints/{id}` | blueprints:read |
| `PUT /api/blueprints/{id}` | blueprints:write |
| `DELETE /api/blueprints/{id}` | blueprints:write |

## Storage

Blueprints use the same entity store as everything else: `blueprints.json`
next to the cluster file for the JSON backend, or a `blueprints` table
for SQL backends (created by schema migration 2).
