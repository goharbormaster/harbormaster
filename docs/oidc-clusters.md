# Connecting clusters via OIDC

Clusters whose API server trusts an OIDC issuer can be connected
without kubeconfig certificates. HarborMaster brokers the login,
stores the refresh token, and authenticates to the cluster through
an exec credential plugin (`harbormaster credential get-token`).

## Providers

Any issuer the cluster apiserver trusts (`--oidc-issuer-url`) works
cluster-side: Keycloak, Dex, Zitadel, Entra ID, Okta, Google,
Auth0, etc. HarborMaster's own broker login, however, uses the
issuer configured in Settings → OIDC.

Cloud IAM clusters use their vendor exec plugins. The Docker image
bundles `kubelogin` (AKS/generic OIDC) and `aws-iam-authenticator`
(EKS) on PATH. Other plugins (e.g. `gcloud`) must exist on the
server host's PATH; imported kubeconfigs are used as-is.

LDAP/AD has no native apiserver support. Front it with Dex's LDAP
connector and use the normal OIDC flow, or use HarborMaster's own
LDAP login for the UI with kubeconfig-based cluster access.

## Flow

1. Configure the **same issuer** in Settings → OIDC (issuer, client
   ID/secret are reused for brokering) and make sure the cluster's
   apiserver trusts it (`--oidc-client-id` must match the token
   audience).
2. **Cluster Management → Connect via OIDC**
   (`POST /api/clusters/oidc/connect`, requires `clusters:create`):
   name, API server URL, issuer (prefilled from settings), optional
   domain, CA cert or insecure-skip-TLS. If omitted, the domain
   defaults to the issuer hostname, then `external`.
3. If the server holds no credential for this issuer+client yet
   (exact subject match first, else the latest credential for the
   issuer), the response carries a broker login URL
   (`/api/auth/oidc/broker/start`); `offline_access` is added to the
   configured scopes automatically. The refresh token is stored in
   `<data-dir>/credentials/oidc.json` (0600), keyed by
   `subject|issuer|clientID`.
4. The generated kubeconfig execs
   `harbormaster credential get-token --data-dir … --issuer …`
   (plus `--subject` / `--client-id` when known). The helper
   returns the stored ID/access token, refreshing through the
   token endpoint when within 1 minute of expiry and rotating the
   stored refresh token when the provider issues a new one. The
   client secret is read at runtime from
   `HARBORMASTER_OIDC_CLIENT_SECRET` and never persisted.
5. With an existing credential, the cluster is inspected at connect
   time and flipped to Ready on success; on failure it is stored
   registered/pending (no broker URL is returned). Without a
   credential it is stored registered, and completing the broker
   login re-verifies pending OIDC clusters and flips those that now
   authenticate to Ready.

A normal UI OIDC login also stores its refresh token when the
provider issues one, so later connects need no broker round-trip.

## Managed clusters: apiserver OIDC at provision time

In **Create Cluster** (or the cluster's **Settings** tab), enable
*Cluster OIDC authentication* and set the issuer URL and client ID
(both required when enabled) and the username/groups claims
(defaults `preferred_username` / `groups`). At `kubeadm init`,
`buildKubeadmInitCmd` passes `--oidc-issuer-url`,
`--oidc-client-id`, `--oidc-username-claim`, and
`--oidc-groups-claim`. HarborMaster's own admin kubeconfig (client
certs) is unaffected. In-place Kubernetes upgrades preserve the
existing apiserver configuration; changing these settings takes
effect on the next deploy / Apply & Re-deploy.

The issuer must be reachable **from the control-plane nodes**.
Cluster RBAC still decides what each identity may do — map IdP
groups to cluster `Role`/`ClusterRoleBinding`s as usual.

### Bundled Dex (incl. LDAP)

The Helm chart can deploy [Dex](https://dexidp.io) alongside
HarborMaster (`dex.enabled=true`; `dex.configYaml` is required — the
chart fails if it is empty). The chart exposes Dex as a ClusterIP
service only; DNS, TLS termination, and external routing for the
issuer URL are the operator's job.

```bash
helm install harbormaster deploy/helm/harbormaster \
  --set dex.enabled=true \
  --set dex.configYaml='issuer: https://dex.example.com
storage: {type: memory, config: {}}
web: {http: 0.0.0.0:5556}
oauth2: {skipApprovalScreen: true}
staticClients:
  - id: harbormaster
    redirectURIs:
      - https://harbormaster.example.com/auth/callback
      - https://harbormaster.example.com/api/auth/oidc/broker/callback
    name: HarborMaster
    secret: CHANGE_ME
connectors:
  - type: ldap
    id: ldap
    name: LDAP
    config:
      host: ad.example.com:389
      bindDN: cn=admin,dc=example,dc=com
      bindPW: secret
      userSearch:
        baseDN: dc=example,dc=com
        filter: "(objectClass=person)"
        username: sAMAccountName
        idAttr: DN
      groupSearch:
        baseDN: dc=example,dc=com
        filter: "(objectClass=group)"
        userAttr: DN
        groupAttr: member'
```

Point both HarborMaster's OIDC settings and the clusters' apiserver
OIDC issuer at Dex (`https://dex.example.com`). The same Dex
credentials then sign in to HarborMaster and (via brokered tokens)
to clusters. Memory storage resets on Dex restart — use file or
Kubernetes storage beyond labs.

## Webhook token authentication (HarborMaster-native identities)

Managed clusters can authenticate users through HarborMaster itself.
Enable **Webhook token authentication** in the create form or
Cluster Settings tab and set the TokenReview endpoint URL (this
server's `/api/webhook/tokenreview`, reachable from the
control-plane nodes over HTTPS); optionally pin the webhook server
CA, or set insecure-skip-TLS instead. The URL is required when
enabled. At kubeadm init HarborMaster writes
`/etc/kubernetes/webhook.kubeconfig` on each control plane and
passes `--apiserver-extra-args=authentication-token-webhook=…,
authentication-token-webhook-cache-ttl=30s`. A per-cluster shared
secret is generated when webhook auth is enabled with none set
(register, settings save, and lazily on token mint), stored on the
cluster record, and preserved across settings patches. The
apiserver presents it as a bearer token; the webhook identifies the
cluster by it and answers `authenticated:false` (HTTP 200) for
unknown secrets or invalid user tokens.

Accepted user tokens:

- **Cluster JWTs** minted by HarborMaster (24h, HS256, scoped to one
  cluster, signed by `<data-dir>/credentials/webhook-signing.key`,
  0600, generated on first use): `POST
  /api/clusters/{id}/webhook-kubeconfig` (requires
  `clusters:kubeconfig`) returns token, expiry, and a bearer-token
  kubeconfig. Rotating the signing key invalidates outstanding
  cluster tokens.
- **Personal API tokens** — re-resolved through the normal token
  path on each request, so group/role changes and revocations
  apply immediately.

The webhook returns username, subject UID, and groups; authorize
them with ordinary cluster RBAC bindings. This covers every
HarborMaster identity type (local, managed, LDAP, OIDC) with no
external IdP and no cluster-side OIDC issuer, at the cost of the
apiserver depending on HarborMaster being reachable (the 30s cache
absorbs brief outages). Changes take effect on the next deploy /
Apply & Re-deploy.

## Builtin OIDC provider apps

The catalog ships provider definitions as builtin apps of type
`oidc`: `dex`, `keycloak-provider`, `zitadel`. They are never
installed onto clusters. They appear as a picker in the
create-cluster form's *Cluster OIDC authentication* section and
the Cluster Settings tab. `issuerUrl`/`clientId` fields map onto
the apiserver OIDC config; all other fields (e.g. Dex LDAP host,
bind DN/password, base DN) are stored on the cluster record as
`providerFields`, with the selection in
`config.oidc.providerAppId`. Provider fields are reference data
only — they do not configure the provider itself.

## Notes and limits

- Connecting requires `clusters:create`. Authorization inside the
  cluster remains the cluster's RBAC (username/groups from token
  claims per `--oidc-username-claim` / `--oidc-groups-claim`).
- Redirect URIs to register at the IdP:
  `<scheme>://<host>/api/auth/oidc/broker/callback` (broker flow)
  and `<scheme>://<host>/auth/callback` (UI login).
- Plugin token caches live wherever the plugin puts them; run the
  server with a writable HOME/data dir.
- Revocation: remove the credential entry from
  `<data-dir>/credentials/oidc.json` and/or revoke the grant at the
  IdP. Cluster-side RBAC changes apply per request because the
  apiserver validates tokens itself.
