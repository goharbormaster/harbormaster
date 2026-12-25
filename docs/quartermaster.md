# Quartermaster (credentials)

Quartermaster is HarborMaster's credential vault: an envelope-encrypted
secret store inside the selected entity store (JSON files or the shared
SQL pool). Secrets are write-only over the API - they are never returned,
only metadata is listed. The master key (KEK) is never stored by
HarborMaster: set `HARBORMASTER_QUARTERMASTER_KEY` (32 bytes, hex or
base64) or `HARBORMASTER_QUARTERMASTER_KEY_FILE`, and the server refuses
to start without it.

## Entry kinds

| Kind | Scope | Used for |
|---|---|---|
| `ssh-password` | user | SSH passwords (clusters, nodes, bare-metal hosts) |
| `ssh-private-key` | user | SSH private keys |
| `api-token` | user | API tokens for integrations |
| `generic-secret` | user | Anything else - the kind every plugin/integration secret uses |
| `webhook-secret` | system | Per-cluster TokenReview webhook secret |
| `webhook-signing-key` | system | Cluster token signing key |
| `oidc-refresh-token` | system | Brokered OIDC refresh tokens |

System records are created by HarborMaster itself and cannot be deleted
or rotated from the API. The `system/` name prefix is reserved for them:
user credentials cannot use it, and a system lookup never matches a user
entry.

Permissions: `quartermaster:read` (list metadata - also what fills the
credential pickers), `quartermaster:write` (create/rotate/delete/metadata),
`quartermaster:use` (attach a credential in SSH forms and the exec-token
endpoint; drydock and app payloads are gated by their own route
permissions - `clusters:create`/`clusters:deploy`/`apps:install` - and
resolution itself is server-internal during operations).

## Referencing a credential

References are `qm:<credential-id>` strings, resolved server-side at use
time - never persisted back as plaintext:

- **Settings secrets**: OIDC client secret, LDAP bind password, Redis URL
  and the ExternalDNS webhook token accept `qm:<id>` (Settings → the
  matching tab). The settings file keeps the reference.
- **Plugin configs**: drydock connection/additional/per-node fields,
  barrelman channel configs (all scopes) and plugin settings are resolved
  right before the plugin is initialized or an alert is delivered.
- **Schema `credential` fields**: a plugin declaring `type: credential`
  gets the masked input plus a Quartermaster picker in the UI; the stored
  value is the `qm:<id>` reference.
- **Cluster webhook auth**: the per-cluster webhook secret is custodied as
  a `webhook-secret` system record; the cluster record keeps the
  reference and TokenReview resolves it before comparing.

### Templating in app values (Helm/manifests)

App install/update payloads support the same vault in templates:

```yaml
# Helm values
postgresql:
  auth:
    password: "{{ Quartermaster.db-password }}"
```

```yaml
# ExternalDNS, registering hosts into HarborMaster's own DNS
extraArgs:
  - --provider=webhook
  - --webhook-provider-url=http://harbormaster.example.com:8080/api/webhook/externaldns/{{ Quartermaster.external-dns-token }}
```

`{{ Quartermaster.<name-or-id> }}` is the readable form; the short
`{{ qm:<credential-id> }}` form is accepted too.

Rules:

- `<name-or-id>` is a credential name or its `cred_...` ID; `qm:<id>` is
  the explicit reference form.
- Templates are rendered for the values YAML (including the catalog's
  default values), each declared field value, and the rendered
  manifest/kustomize output before `kubectl apply` - ordinary Go-template
  expressions such as `{{ .Fields.replicas }}` or `{{ .ClusterName }}`
  are left untouched.
- The resolved payload is never persisted or written to job logs; an
  unknown reference aborts the install with the template named.
- Only user entries are referenceable - system records are refused.

## Expiry and rotation

Each user entry can carry an expiry date and a rotation interval (days):
`PUT /api/quartermasters/{id}/metadata` or the fields in the Quartermaster
view. A background check raises a `quartermaster.credential-due`
barrelman alert (once per credential, reason and day) when an entry is
expired, expires within 14 days, or is due for rotation. `POST
/api/quartermasters/{id}/rotate` replaces the secret and can update the
metadata in the same call.

## References and deletion

`GET /api/quartermasters/{id}/references` lists every place that uses a
credential (cluster SSH configs and nodes, bare-metal hosts, webhook
secrets, drydock configs, barrelman scopes and the persisted settings).
Deleting a referenced credential is refused with that list.

## Exec credential helper

`harbormaster credential get-token` is the exec plugin in
HarborMaster-generated kubeconfigs. It has two modes:

- **Local file** (default): reads `<data-dir>/credentials/oidc.json`,
  refreshing against the issuer when needed (`HARBORMASTER_OIDC_CLIENT_SECRET`
  supplies the client secret). Works offline, single machine.
- **Server** (`--server <url> --token <api-token>`, or
  `$HARBORMASTER_SERVER`/`$HARBORMASTER_TOKEN`): asks
  `POST /api/auth/exec-token` (permission `quartermaster:use`) and the
  server resolves the vault credential for the caller's identity. Use
  this in HA deployments - the credential store lives in the shared
  store, so any replica can answer. If the server is unreachable it falls
  back to the local file.

## High availability

The vault is part of the shared entity store, so every replica reads the
same credentials; all replicas must be configured with the same KEK.
Brokered OIDC credentials are stored as system records (migrated once
from `credentials/oidc.json`, which is renamed to `.migrated`).

## What stays outside the vault

The KEK itself, store DSN credentials (needed to open the store), the
static bearer token and local admin password (login bootstrap), and TLS
certificate/key files. External custodians (HashiCorp Vault KV v2,
Kubernetes Secrets) are on the roadmap as reference-only entries.
