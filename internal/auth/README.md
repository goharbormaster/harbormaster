# auth

`github.com/goharbormaster/harbormaster/internal/auth`

Authentication and authorization. Local and managed-user password login, persisted sessions (entity store, or optional Redis via `HARBORMASTER_REDIS_URL`), per-user API tokens (hash-only storage), OIDC SSO plus the brokered-credential flow, LDAP/LDAPS bind authentication, managed users/groups in the shared store, and the permission model: groups → per-route permissions with canonicalization of legacy grant strings, including mapping external OIDC/LDAP groups onto managed groups. Includes login throttling and live session revocation on disable/delete.

Package documentation:

```go
Package auth provides authentication and RBAC for HarborMaster:

- local username/password login (bcrypt-hashed at startup, never
stored) issuing sessions carrying an authorized Identity;
- a static bearer token for API/CLI clients (group-configurable);
- external OIDC providers (see backend/oidc.go) whose verified claims
(including the groups claim) are mapped onto managed groups here.

Sessions are persisted in the selected entity store (or an optional
Redis when HARBORMASTER_REDIS_URL is set), so restarts and upgrades
keep users signed in. Authorization is permission-based: routes
declare a Permission, identities carry group grants -> expanded permissions.
```

## Exported API

**Types:** `Service`, `Option`, `ClusterTokenClaims`, `OIDCCredential`, `CredentialStore`, `UserInput`, `ProfileInput`, `GroupInput`, `LDAPUser`, `LDAPAuthenticator`, `Permission`, `Role`, `Identity`, `StoredToken`, `TokenMeta`

**Constants and variables:** `ErrOIDCCredentialNotFound`, `PermWildcard`, `PermClustersRead`, `PermClustersCreate`, `PermClustersDeploy`, `PermClustersDelete`, `PermClustersSettings`, `PermClustersPower`, `PermClustersKubeconfig`, `PermNodesManage`, `PermDomainsRead`, `PermDomainsWrite`, `PermBareMetalRead`, `PermBareMetalWrite`, `PermResourcesRead`, `PermResourcesWrite`, `PermAppsRead`, `PermAppsInstall`, `PermAppsUninstall`, `PermAppsCatalog`, `PermDrydocksRead`, `PermDrydocksManage`, `PermBarrelmenRead`, `PermBarrelmenWrite`, `PermBarrelmenManage`, `PermBarrelmenClusterRead`, `PermBarrelmenClusterWrite`, `PermBarrelmenDomainRead`, `PermBarrelmenDomainWrite`, `PermJobsRead`, `PermJobsCancel`, `PermServerShutdown`, `PermSettingsRead`, `PermSettingsWrite`, `PermUsersRead`, `PermUsersWrite`, `PermNetworksRead`, `PermNetworksWrite`, `PermQuartermasterRead`, `PermQuartermasterWrite`, `PermQuartermasterUse`, `PermAPIAccess`, `AllPermissions`, `RoleAdmin`, `RoleOperator`, `RoleViewer`, `RoleNetworkAdmin`, `RoleDeveloper`, `ErrTooManyTokens`

**Functions:** `WithTokenStore`, `WithUserStore`, `WithGroupStore`, `WithSessionStore`, `New`, `LoadOrCreateClusterSigningKey`, `NewCredentialStore`, `ManagedSubject`, `NewLDAPAuthenticator`

**Methods:** `Enabled`, `LDAPEnabled`, `AuthenticateLDAP`, `TTL`, `Username`, `VerifyPassword`, `VerifyToken`, `CreateSession`, `CreateSessionForIdentity`, `ValidSession`, `SessionIdentity`, `AdoptSessionsFrom`, `DeleteSession`, `SignClusterToken`, `ParseClusterToken`, `PreferredToken`, `Get`, `LatestForIssuer`, `Put`, `GetValidToken`, `ListUsers`, `GetUser`, `CreateUser`, `UpdateUser`, `UpdateManagedProfile`, `DeleteUser`, `ListGroups`, `GetGroup`, `CreateGroup`, `EnsureBuiltinGroups`, `UpdateGroup`, `DeleteGroup`, `AuthenticateManagedUser`, `ListTokensForUser`, `RevokeTokenForUser`, `Ping`, `Authenticate`, `HasPermission`, `TokenIdentity`, `LocalIdentity`, `NewLDAPIdentity`, `NewOIDCIdentity`, `PasswordEnabled`, `HasToken`, `CreatePersonalToken`, `ListPersonalTokens`, `RevokePersonalToken`, `IdentityForToken`

## Notes

- Builtin groups `admin`/`operator`/`user`/`network-admin`/`developer` are seeded when missing and never overwritten; they are flagged `builtin: true`, cannot be deleted via the API, and their permissions are read-only in the UI.
- OIDC/LDAP sign-in is stateless: it does not create managed user records.
- External groups listed in the group mapping (`GroupMappings` / Settings → Authentication & Groups) resolve to a managed group, whose permissions are merged into the identity; the mapped group name is also appended to `Identity.Groups`.
- The static bearer token is resolved through the builtin `admin` group (`TokenGroup`), and OIDC/LDAP users whose groups map to nothing fall back to the builtin `user` group (`DefaultGroup`). The token group must hold `api:access` (the backend enforces it), so a non-admin group can be allowed to use the token without being granted everything.
