# Authentication: connecting OIDC and LDAP

HarborMaster can sign people in three ways:

- **Local accounts** — the bootstrap administrator (`HARBORMASTER_AUTH_USERNAME`/`_PASSWORD`) and users created in **Settings → Users & Groups**.
- **OIDC (single sign-on)** — Keycloak, Authentik, Dex, Zitadel, Google, Entra ID, or any provider with a discovery document.
- **LDAP** — Active Directory, OpenLDAP, or any LDAPv3 directory.

Whatever the source, a signed-in person ends up with a set of
**permissions** (what they may do) derived from their **local groups**
(admin/operator/user/network-admin/developer or custom groups you create). Directory **groups**
are mapped onto those local groups. Nothing here is required to run
HarborMaster: the local administrator keeps working even when SSO is
configured.

## How groups are resolved

HarborMaster attaches OIDC groups to **managed local groups** (the builtin
`admin`, `operator`, `user`, `network-admin` and `developer` groups, plus
any groups you create). Builtin groups are flagged `builtin: true` by the
API, cannot be deleted, and their permissions are read-only in the UI (only
custom groups are edited there). For OIDC and LDAP users the login
response's group names are resolved like this, and the results are unioned:

1. **Group mapping** (see [Mapping directory groups](#mapping-directory-groups-onto-local-groups)):
   each mapped local group contributes *its* permissions, and its name
   is added to the identity.
2. Any directory group that happens to share a local group's name also
   contributes that group's permissions.

If nothing matched, the **default group** applies (builtin `user` unless
changed), and with **require mapped group** enabled, unmapped users are
denied outright. The static API token uses the separate **token group**
(builtin `admin` by default); whatever group it points to must hold the
`api:access` permission, so you can give a limited group CLI/API access
without making it admin.

Custom permission presets defined via `HARBORMASTER_ROLES_JSON` grant
only their listed permissions; they can be attached to a group in
**Users & Groups**.

## OIDC

### What to ask your identity-provider administrator for

| Item | Example | Notes |
|---|---|---|
| Issuer URL | `https://idp.example.com/realms/harbormaster` | Must serve `/.well-known/openid-configuration` |
| Client ID | `harbormaster` | A confidential client |
| Client secret | `…` | Keep it out of screenshots and the repo |
| Redirect URI | `https://harbormaster.example.com/auth/callback` | Register exactly this |
| Groups claim | `groups` | The claim carrying group names |

### 1. Register the application at the provider

The steps are similar everywhere; Keycloak as an example:

1. Create (or reuse) a realm, then **Clients → Create client**.
2. Client ID `harbormaster`, Client authentication **On** (confidential).
3. **Valid redirect URIs**: `https://harbormaster.example.com/*`
   (plus `http://localhost:8080/*` for local tests).
4. Copy the secret from the **Credentials** tab.
5. On the client's **Client scopes** page, add a group membership mapper
   so the token carries groups (Keycloak: *Add mapper → By configuration →
   Group Membership*, token claim name `groups`, "Full group path" off).
6. Create users/groups at the provider and put people into groups.

For Authentik/Dex/Zitadel use their equivalents (application + provider,
static client, group scope); Google/Entra ID need the groups claim
enabled on the app registration.

### 2. Configure HarborMaster

In **Settings → OIDC Provider (SSO)** (or via environment):

```bash
HARBORMASTER_OIDC_ISSUER_URL=https://idp.example.com/realms/harbormaster
HARBORMASTER_OIDC_CLIENT_ID=harbormaster
HARBORMASTER_OIDC_CLIENT_SECRET=...      # from your secret manager
HARBORMASTER_OIDC_REDIRECT_URL=https://harbormaster.example.com/auth/callback
HARBORMASTER_OIDC_GROUPS_CLAIM=groups
```

The client secret is write-only: the UI shows a sentinel, and saving
without retyping it keeps the stored value. It also accepts a
`qm:<credential-id>` Quartermaster reference, resolved server-side at
use time. Settings apply live.

### 3. Verify

Open the login page: **Sign in with SSO** appears once OIDC is
configured. Sign in as a test user, then check the profile menu (or
`GET /api/auth/me`) for the groups and permissions you expect.

### Troubleshooting

- **Issuer mismatch** (`iss` claim does not match) — the issuer URL must
  be exactly the one in the discovery document, and reachable both from
  the browser and from the HarborMaster server.
- **Redirect URI mismatch** at the provider — register the exact
  callback URL (scheme, host, port, path).
- **No groups** — the groups mapper/claim is missing or named
  differently; compare with the token at the provider's debugger.
- **Signed in but no permissions** — the groups did not map to any
  local group: add them under **Group mapping** (or rename them to match
  a local group), or rely on the default group.

## LDAP

### What to collect first

| Item | Active Directory | OpenLDAP |
|---|---|---|
| Server URL | `ldaps://dc1.corp.example.com` | `ldap://ldap.example.com:389` |
| Bind account | `CN=svc-harbor,OU=Service,DC=corp,DC=example,DC=com` | `cn=admin,dc=example,dc=org` |
| User base DN | `OU=Users,DC=corp,DC=example,DC=com` | `ou=people,dc=example,dc=org` |
| User filter | `(sAMAccountName=%s)` | `(uid=%s)` |
| Group base DN | `OU=Groups,DC=corp,DC=example,DC=com` | `ou=groups,dc=example,dc=org` |
| Group filter | `(member=%s)` | `(member=%s)` |

### Configure and save

In **Settings → LDAP (Directory)**:

1. Enter the URL(s) — comma-separated for failover.
2. Enter the bind DN and password (write-only; prefer a read-only
   service account). The password may also be a `qm:<credential-id>`
   Quartermaster reference.
3. Set the user base DN, filter (`%s` is the escaped username/email),
   and the username/email attributes.
4. Optionally enable the group search: group base DN, group filter
   (`%s` = the user's DN), group name attribute (`cn`).
5. Use **StartTLS** for `ldap://` or `ldaps://` directly; *skip
   certificate verify* is for labs only.
6. Save — the server checks reachability before applying.

Environment equivalents: `HARBORMASTER_LDAP_URL`, `_BIND_DN`,
`_BIND_PASSWORD`, `_BASE_DN`, `_USER_FILTER`, `_USERNAME_ATTR`,
`_EMAIL_ATTR`, `_GROUP_BASE_DN`, `_GROUP_FILTER`, `_GROUP_NAME_ATTR`,
`_USE_STARTTLS`, `_INSECURE_SKIP_VERIFY` (full table in
[settings.md](settings.md)).

## Mapping directory groups onto local groups

Directory groups are usually managed by an IT team, while HarborMaster
*permissions* are managed by the people who run clusters. The mapping
keeps both worlds apart: one row per pair **identity-provider group →
local HarborMaster group**, and the local group's permissions are
inherited at login. It works the same for OIDC and LDAP.

1. Create the local group once under **Settings → Users & Groups**
   (e.g. `platform-admins`) and grant it permissions there.
2. Open **Settings → Authentication & Groups → Group mapping**.
3. Type the directory group name (e.g. `keycloak-admins`, or an AD
   group CN) in the left field and pick the local group from the
   right-hand list.
4. Add, remove, or reorder rows freely; **Save**.

At the next login the mapped user's identity contains both the
directory groups and the mapped local group, and gets the union of all
their permissions. An empty list is allowed and clears the
mapping; environment configuration uses
`HARBORMASTER_GROUP_MAPPINGS_JSON`
(`[{"external":"keycloak-admins","local":"platform-admins"}]`).

**Tip for piloting:** map one small group first, verify with a test
account, and only then widen. The profile page shows the effective
groups and permissions for the signed-in user.
