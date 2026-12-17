# auth

`github.com/goharbormaster/harbormaster/internal/auth`

Authentication and authorization. Local and managed-user password login, persisted sessions (entity store, or optional Redis via `HARBORMASTER_REDIS_URL`), per-user API tokens (hash-only storage), OIDC SSO plus the brokered-credential flow, LDAP/LDAPS bind authentication, managed users/groups in the shared store, and the permission model: groups → roles → per-route permissions with canonicalization of legacy grant strings. Includes login throttling and live session revocation on disable/delete.

Package documentation:

```go
Package auth provides authentication and RBAC for HarborMaster:

- local username/password login (bcrypt-hashed at startup, never
stored) issuing sessions carrying an authorized Identity;
- a static bearer token for API/CLI clients (role-configurable);
- external OIDC providers (see backend/oidc.go) whose verified claims
(including the groups claim) are mapped to roles here.

Sessions are persisted in the selected entity store (or an optional
Redis when HARBORMASTER_REDIS_URL is set), so restarts and upgrades
keep users signed in. Authorization is permission-based: routes
declare a Permission, identities carry roles -> expanded permissions.
```

## Exported API

**Types:** `Service`, `Option`, `ClusterTokenClaims`, `OIDCCredential`, `CredentialStore`, `UserInput`, `ProfileInput`, `GroupInput`, `RoleDef`, `LDAPUser`, `LDAPAuthenticator`, `Permission`, `Role`, `Identity`, `StoredToken`, `TokenMeta`

**Constants and variables:** `ErrOIDCCredentialNotFound`, `PermWildcard`, `PermClustersRead`, `PermClustersCreate`, `PermClustersDeploy`, `PermClustersDelete`, `PermClustersSettings`, `PermClustersPower`, `PermClustersKubeconfig`, `PermNodesManage`, `PermDomainsRead`, `PermDomainsWrite`, `PermBareMetalRead`, `PermBareMetalWrite`, `PermResourcesRead`, `PermResourcesWrite`, `PermAppsRead`, `PermAppsInstall`, `PermAppsUninstall`, `PermAppsCatalog`, `PermDrydocksRead`, `PermDrydocksManage`, `PermBarrelmenRead`, `PermBarrelmenWrite`, `PermBarrelmenManage`, `PermBarrelmenClusterRead`, `PermBarrelmenClusterWrite`, `PermBarrelmenDomainRead`, `PermBarrelmenDomainWrite`, `PermJobsRead`, `PermJobsCancel`, `PermServerShutdown`, `PermSettingsRead`, `PermSettingsWrite`, `PermUsersRead`, `PermUsersWrite`, `AllPermissions`, `RoleAdmin`, `RoleOperator`, `RoleViewer`, `ErrTooManyTokens`

**Functions:** `WithTokenStore`, `WithUserStore`, `WithGroupStore`, `WithSessionStore`, `New`, `LoadOrCreateClusterSigningKey`, `NewCredentialStore`, `ManagedSubject`, `NewLDAPAuthenticator`

**Methods:** `Enabled`, `LDAPEnabled`, `AuthenticateLDAP`, `TTL`, `Username`, `VerifyPassword`, `VerifyToken`, `CreateSession`, `CreateSessionForIdentity`, `ValidSession`, `SessionIdentity`, `AdoptSessionsFrom`, `DeleteSession`, `SignClusterToken`, `ParseClusterToken`, `PreferredToken`, `Get`, `LatestForIssuer`, `Put`, `GetValidToken`, `RoleDefinitions`, `ListUsers`, `GetUser`, `CreateUser`, `UpdateUser`, `UpdateManagedProfile`, `DeleteUser`, `ListGroups`, `GetGroup`, `CreateGroup`, `EnsureBuiltinGroups`, `UpdateGroup`, `DeleteGroup`, `AuthenticateManagedUser`, `ListTokensForUser`, `RevokeTokenForUser`, `Ping`, `Authenticate`, `HasPermission`, `RolesForGroups`, `TokenIdentity`, `LocalIdentity`, `NewLDAPIdentity`, `NewOIDCIdentity`, `PasswordEnabled`, `HasToken`, `CreatePersonalToken`, `ListPersonalTokens`, `RevokePersonalToken`, `IdentityForToken`

## Notes

- Builtin groups `admin`/`operator`/`user` are seeded when missing and never overwritten.
- OIDC/LDAP sign-in is stateless: it does not create managed user records.
