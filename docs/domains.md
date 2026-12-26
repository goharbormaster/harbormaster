# Domains

A cluster's domain is derived by `domainOf` in this order:

1. `ClusterRecord.Domain` (non-empty), else
2. `ClusterConfig.ClusterDomain` (non-empty), else
3. `default`.

Kubeconfig imports set both fields to `external`. OIDC-connected
clusters set `Domain` from the connect request, defaulting to the
issuer hostname, then `external`. The create-cluster form's domain
field is a combobox over existing domains; custom values allowed.

Managed domain records live on the selected store (`domains.json`
next to the cluster store file, or the `domains` SQL table). Create
them (Domains view) before any cluster references
them; `description` is optional. The create dialog also assigns
managed users to the domain (`users`, managed-user IDs): members
are listed in the domain detail and shown in user info (the
Users & Groups edit form and the Jobs user-info dialog).
Membership alone grants no extra permissions. A domain can also bind IdP groups (`groups`:
Keycloak `groups` claim values or LDAP group CNs/DNs) — membership resolution is strict by user kind:
managed users count via explicit assignment or `localGroups`,
OIDC/LDAP users via `groups` (both case-insensitive) — and mapped
groups are listed in the domain detail. Local (HarborMaster)
groups can likewise be bound (`localGroups`, picked from existing
groups in the create dialog) — managed users in those groups
count as members too, resolved consistently in domain detail and
user info. Membership is assignable
from both sides: the create-domain dialog (users + groups) and
the Users & Groups user form (domains synced into the domain
records, removed on user delete). Group mapping stays separate, in Settings →
Authentication & Groups. Names are lowercased and validated
as DNS-style labels (400 if invalid, 409 if the record exists).
Managed domains are listed even with zero clusters, with a
*Managed* badge. Derived-only domains (from cluster records, with
no stored record) have no record to delete.

Domain settings (`PUT /api/domains/{domain}`, `domains:write`):
managed records can be edited after creation — the **Settings**
button next to *Inspect* on each domain card (also in the domain
detail header) opens a dialog for the description, assigned
managed users, IdP groups, and local groups. The endpoint applies
only the fields present in the request (omitted = unchanged,
explicit empty = cleared), normalizes them like creation, and
bumps `updatedAt`; names without a managed record return 404, so
derived-only domains gain settings only once a record is created
for them.

Delete rules (`DELETE /api/domains/{domain}`, `domains:write`):

- No managed record → 404 (including derived-only domains; move or
  delete their clusters first).
- Managed record still referenced by clusters → 409.
- Empty managed record → deleted together with its DNS zone and manual
  records, its domain-scoped address pools (global pools stay), and its
  domain barrelman scope.

The Domains view (top navigation) groups clusters by domain:

- **Domain list** (`GET /api/domains`, `domains:read`) — one card
  per domain, sorted case-insensitively: description for managed
  records, cluster/node counts, member cluster names, *Managed*
  badge for stored records.
- **Domain inspection** (`GET /api/domains/{domain}`,
  `domains:read`) — 404 when the name is neither a managed record
  nor derived from any cluster. Shows:
  - **Clusters**: status, platform, Kubernetes version, node count
    and names; click through to the cluster page.
  - **Installed applications**, aggregated across the domain's
    clusters (clusters without a kubeconfig are skipped): Helm
    releases and grouped manifest-app instances, with namespace,
    chart/version or app version, status, and URL where known.
    Per-cluster failures appear in the response `errors` list
    instead of failing the whole inspection.
  - **Users** who operate the domain's clusters, aggregated from
    persisted job history (at most 1000 job records are scanned):
    username/subject, provider, group snapshot union (sorted), job
    count, last activity. Jobs are keyed by subject (falling back
    to username); legacy jobs without a cluster ID match by cluster
    name.
  - **Networks**: the domain's address pools (domain-scoped and global)
    with CIDR, gateway, VLAN and scope.
  - **DNS zones**: the domain's forward zones (its own and each cluster's
    `clusterDomain` zone) and the generated PTR zones, with kind, serial,
    primary NS, cluster count and manual/generated record counts; click
    through to the zone detail.

Creating a managed record requires `domains:write`. Domains are a
grouping/inspection concept only: they do not restrict which
clusters, apps, or users can be managed. See
[security.md](security.md).
