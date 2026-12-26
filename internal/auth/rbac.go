package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// Permission is a single authorization capability checked per route
// (see backend/routes.go). Roles bundle permissions; groups (from an OIDC
// provider, or the convenience env lists) bundle roles.
type Permission string

const (
	PermWildcard Permission = "*"

	PermClustersRead       Permission = "clusters:read"
	PermClustersCreate     Permission = "clusters:create"
	PermClustersDeploy     Permission = "clusters:deploy" // includes clean (kubeadm reset)
	PermClustersDelete     Permission = "clusters:delete"
	PermClustersSettings   Permission = "clusters:settings"
	PermClustersPower      Permission = "clusters:power"
	PermClustersKubeconfig Permission = "clusters:kubeconfig"

	PermNodesManage Permission = "nodes:manage" // add/delete/cordon/drain nodes (VM and bare-metal)

	PermDomainsRead  Permission = "domains:read"  // domain list + inspection (clusters/apps/users aggregate)
	PermDomainsWrite Permission = "domains:write" // create/delete managed domain records

	PermBareMetalRead  Permission = "baremetal:read"
	PermBareMetalWrite Permission = "baremetal:write" // inventory CRUD (hosts are never autoscaled)

	PermResourcesRead  Permission = "resources:read"
	PermResourcesWrite Permission = "resources:write"

	PermAppsRead      Permission = "apps:read"
	PermAppsInstall   Permission = "apps:install"
	PermAppsUninstall Permission = "apps:uninstall"
	PermAppsCatalog   Permission = "apps:catalog" // upload/delete catalog packages

	PermDrydocksRead   Permission = "drydocks:read"
	PermDrydocksManage Permission = "drydocks:manage" // install/remove plugins (code execution)

	PermBarrelmenRead  Permission = "barrelmen:read"
	PermBarrelmenWrite Permission = "barrelmen:write" // scope configs + test sends
	// Installing/removing barrelman binaries executes uploaded code
	// as the server user (validation dispenses the plugin), so it is
	// gated like drydocks:manage — admin-equivalent, not in operator.
	PermBarrelmenManage Permission = "barrelmen:manage"

	// Scoped barrelmen: each scope (cluster / domain) carries its own
	// barrelman settings, gated separately from the HarborMaster-wide
	// global scope above. The global read/write permissions imply the
	// scoped ones (see HasPermission); a scoped write implies its read.
	PermBarrelmenClusterRead  Permission = "barrelmen:cluster:read"
	PermBarrelmenClusterWrite Permission = "barrelmen:cluster:write"
	PermBarrelmenDomainRead   Permission = "barrelmen:domain:read"
	PermBarrelmenDomainWrite  Permission = "barrelmen:domain:write"

	PermJobsRead   Permission = "jobs:read" // job history list/detail (incl. logs)
	PermJobsCancel Permission = "jobs:cancel"

	PermServerShutdown Permission = "server:shutdown"

	PermSettingsRead  Permission = "settings:read"
	PermSettingsWrite Permission = "settings:write"

	// Managed-directory administration (internal users/groups/memberships).
	// Not part of the operator/viewer presets; grant via a custom role
	// (admin holds them through "*").
	PermUsersRead  Permission = "users:read"
	PermUsersWrite Permission = "users:write"

	// Credential vault (encrypted secret manager). Read lists
	// metadata only (secrets are never retrievable); write creates,
	// rotates and deletes user credentials; use allows SSH forms to
	// attach credentials by reference (resolution itself is
	// server-internal during operations).
	PermQuartermasterRead  Permission = "quartermaster:read"
	PermQuartermasterWrite Permission = "quartermaster:write"
	PermQuartermasterUse   Permission = "quartermaster:use"

	// CLI/API access with the static bearer token. The token group
	// (HARBORMASTER_TOKEN_GROUP, admin by default) must hold it, so a
	// non-admin group can be allowed to use the token without being
	// granted every other permission the token might carry.
	PermAPIAccess Permission = "api:access"

	// Cluster blueprints (saved, reusable cluster specifications).
	PermBlueprintsRead  Permission = "blueprints:read"
	PermBlueprintsWrite Permission = "blueprints:write" // create/update/delete

	// Network inventory (underlay address pools, DNS zones and records).
	PermNetworksRead  Permission = "networks:read"
	PermNetworksWrite Permission = "networks:write" // pools, zones and records
)

// AllPermissions lists every concrete permission (custom roles may only
// use these, or "*").
var AllPermissions = []Permission{
	PermClustersRead, PermClustersCreate, PermClustersDeploy, PermClustersDelete,
	PermClustersSettings, PermClustersPower, PermClustersKubeconfig,
	PermNodesManage,
	PermDomainsRead, PermDomainsWrite,
	PermBareMetalRead, PermBareMetalWrite,
	PermResourcesRead, PermResourcesWrite,
	PermAppsRead, PermAppsInstall, PermAppsUninstall, PermAppsCatalog,
	PermDrydocksRead, PermDrydocksManage,
	PermBarrelmenRead, PermBarrelmenWrite, PermBarrelmenManage,
	PermBarrelmenClusterRead, PermBarrelmenClusterWrite,
	PermBarrelmenDomainRead, PermBarrelmenDomainWrite,
	PermJobsRead, PermJobsCancel,
	PermServerShutdown,
	PermSettingsRead, PermSettingsWrite,
	PermUsersRead, PermUsersWrite,
	PermQuartermasterRead, PermQuartermasterWrite, PermQuartermasterUse,
	PermAPIAccess,
	PermBlueprintsRead, PermBlueprintsWrite,
	PermNetworksRead, PermNetworksWrite,
}

func knownPermission(p Permission) bool {
	if p == PermWildcard {
		return true
	}
	return slices.Contains(AllPermissions, p)
}

// Role is a named bundle of permissions.
type Role string

const (
	RoleAdmin        Role = "admin"
	RoleOperator     Role = "operator"
	RoleViewer       Role = "viewer"
	RoleNetworkAdmin Role = "network-admin"
	RoleDeveloper    Role = "developer"
)

// builtinRolePermissions returns the preset roles:
//
//   - admin: everything ("*")
//   - operator: day-2 operations (deploy/power/settings/nodes/
//     resources write/app install+uninstall/bare-metal inventory)
//     but not kubeconfig download, catalog upload, plugin
//     management, global settings, or server shutdown
//   - viewer: read-only (incl. domains and job history)
//   - network-admin: address pools, DNS zones and domain records,
//     with vault use for credentials referenced by them
//   - developer: app installs/updates and cluster inspection, without
//     lifecycle or settings changes
func builtinRolePermissions() map[Role][]Permission {
	return map[Role][]Permission{
		RoleAdmin: {PermWildcard},
		RoleOperator: {
			PermClustersRead, PermClustersCreate, PermClustersDeploy, PermClustersDelete,
			PermClustersSettings, PermClustersPower,
			PermNodesManage,
			PermDomainsRead, PermDomainsWrite,
			PermBareMetalRead, PermBareMetalWrite,
			PermResourcesRead, PermResourcesWrite,
			PermAppsRead, PermAppsInstall, PermAppsUninstall,
			PermDrydocksRead,
			PermBarrelmenRead, PermBarrelmenWrite,
			PermBarrelmenClusterRead, PermBarrelmenClusterWrite,
			PermBarrelmenDomainRead, PermBarrelmenDomainWrite,
			PermJobsRead, PermJobsCancel,
			PermQuartermasterRead, PermQuartermasterWrite, PermQuartermasterUse,
			PermNetworksRead, PermNetworksWrite,
		},
		RoleViewer: {
			PermClustersRead,
			PermDomainsRead,
			PermResourcesRead,
			PermAppsRead,
			PermDrydocksRead,
			PermBarrelmenRead,
			PermBarrelmenClusterRead, PermBarrelmenDomainRead,
			PermJobsRead,
			PermNetworksRead,
		},
		RoleNetworkAdmin: {
			PermClustersRead,
			PermDomainsRead, PermDomainsWrite,
			PermNetworksRead, PermNetworksWrite,
			PermResourcesRead,
			PermJobsRead,
			PermQuartermasterRead, PermQuartermasterUse,
		},
		RoleDeveloper: {
			PermClustersRead,
			PermDomainsRead,
			PermAppsRead, PermAppsInstall, PermAppsUninstall,
			PermResourcesRead,
			PermJobsRead,
			PermNetworksRead,
			PermQuartermasterRead, PermQuartermasterUse,
		},
	}
}

// Identity is an authenticated principal with its resolved roles and
// expanded concrete permissions (computed at authentication time by the
// Service, so HasPermission needs no role definitions).
type Identity struct {
	Subject     string `json:"subject,omitempty"`
	Username    string `json:"username"`
	Email       string `json:"email,omitempty"`
	DisplayName string `json:"displayName,omitempty"`
	FirstName   string `json:"firstName,omitempty"`
	LastName    string `json:"lastName,omitempty"`
	Title       string `json:"title,omitempty"`
	Bio         string `json:"bio,omitempty"`
	// ShowConsole is the user's web-console visibility preference
	// (nil = shown, the default; only local/managed identities carry
	// a server value — IdP identities fall back to a browser pref).
	ShowConsole *bool        `json:"showConsole,omitempty"`
	Provider    string       `json:"provider"` // "local" | "managed" | "token" | "oidc" | "ldap"
	Groups      []string     `json:"groups,omitempty"`
	Roles       []Role       `json:"roles,omitempty"`
	Permissions []Permission `json:"permissions,omitempty"`

	// groupPerms holds direct per-permission grants inherited from
	// managed-group memberships (not serialized; SessionIdentity
	// re-unions them after refreshing role-derived permissions).
	groupPerms []Permission
}

// HasPermission reports whether the identity holds p (directly or via "*").
func (i *Identity) HasPermission(p Permission) bool {
	if i == nil {
		return false
	}
	for _, have := range i.Permissions {
		if have == p || have == PermWildcard {
			return true
		}
		// Barrelmen scope implication: the HarborMaster-global
		// barrelmen permissions cover every scope, and a scoped
		// write covers its scoped read.
		switch have {
		case PermBarrelmenWrite:
			if p == PermBarrelmenClusterWrite || p == PermBarrelmenDomainWrite ||
				p == PermBarrelmenClusterRead || p == PermBarrelmenDomainRead {
				return true
			}
		case PermBarrelmenRead:
			if p == PermBarrelmenClusterRead || p == PermBarrelmenDomainRead {
				return true
			}
		case PermBarrelmenClusterWrite:
			if p == PermBarrelmenClusterRead || p == PermBarrelmenRead {
				return true // scoped editors need the barrelman catalog (list only)
			}
		case PermBarrelmenDomainWrite:
			if p == PermBarrelmenDomainRead || p == PermBarrelmenRead {
				return true
			}
		case PermBarrelmenClusterRead, PermBarrelmenDomainRead:
			if p == PermBarrelmenRead {
				return true
			}
		}
	}
	return false
}

// parseCustomRoles parses HARBORMASTER_ROLES_JSON ({"role":["perm",...]}).
func parseCustomRoles(raw string) (map[Role][]Permission, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var parsed map[string][]string
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, fmt.Errorf("parse HARBORMASTER_ROLES_JSON: %w", err)
	}
	out := make(map[Role][]Permission, len(parsed))
	for name, perms := range parsed {
		role := Role(strings.TrimSpace(name))
		if role == "" {
			return nil, fmt.Errorf("HARBORMASTER_ROLES_JSON: empty role name")
		}
		list := make([]Permission, 0, len(perms))
		for _, p := range perms {
			perm := Permission(strings.TrimSpace(p))
			if !knownPermission(perm) {
				return nil, fmt.Errorf("HARBORMASTER_ROLES_JSON role %q: unknown permission %q", name, p)
			}
			list = append(list, perm)
		}
		out[role] = list
	}
	return out, nil
}

// effectivePermissions expands roles to a sorted concrete permission list.
// A wildcard expands to every permission defined anywhere (builtin +
// custom), so /api/auth/me can always show concrete grants.
func (s *Service) effectivePermissions(roles []Role) []Permission {
	seen := make(map[Permission]bool)
	add := func(p Permission) { seen[p] = true }

	wildcard := false
	for _, role := range roles {
		for _, p := range s.roleDefs[role] {
			if p == PermWildcard {
				wildcard = true
				continue
			}
			add(p)
		}
	}
	if wildcard {
		for _, p := range AllPermissions {
			add(p)
		}
		for _, perms := range s.roleDefs {
			for _, p := range perms {
				if p != PermWildcard {
					add(p)
				}
			}
		}
	}
	out := make([]Permission, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// mappedLocalGroups resolves external group names through the configured
// group mapping (order preserved, de-duplicated).
func (s *Service) mappedLocalGroups(groups []string) []string {
	if s == nil || len(s.groupMappings) == 0 {
		return nil
	}
	var out []string
	seen := make(map[string]bool, len(groups))
	for _, g := range groups {
		local, ok := s.groupMappings[g]
		if !ok || seen[local] {
			continue
		}
		seen[local] = true
		out = append(out, local)
	}
	return out
}

// localGroupRecords loads the managed groups behind names (unknown names
// are ignored; a store error degrades to no mapping).
func (s *Service) localGroupRecords(ctx context.Context, names []string) []model.UserGroup {
	if s == nil || s.groupStore == nil || len(names) == 0 {
		return nil
	}
	groups, err := s.groupStore.List(ctx)
	if err != nil {
		slog.Warn("mapped group lookup failed", "error", err)
		return nil
	}
	byName := make(map[string]model.UserGroup, len(groups))
	for _, g := range groups {
		byName[g.Name] = g
	}
	out := make([]model.UserGroup, 0, len(names))
	for _, name := range names {
		if g, ok := byName[name]; ok {
			out = append(out, g)
		}
	}
	return out
}

// groupGrants resolves managed group names to their stored roles and direct
// permissions (union; unknown groups are ignored).
func (s *Service) groupGrants(ctx context.Context, names []string) (roles []Role, direct []Permission) {
	permSet := make(map[Permission]bool)
	for _, g := range s.localGroupRecords(ctx, names) {
		for _, r := range g.Roles {
			role := Role(r)
			if !slices.Contains(roles, role) {
				roles = append(roles, role)
			}
		}
		for _, p := range g.Permissions {
			permSet[Permission(p)] = true
		}
	}
	direct = make([]Permission, 0, len(permSet))
	for p := range permSet {
		direct = append(direct, p)
	}
	sort.Slice(direct, func(i, j int) bool { return direct[i] < direct[j] })
	return roles, direct
}

// TokenIdentity is the identity presented by the static bearer token; its
// grants come from the configured token group (admin by default).
func (s *Service) TokenIdentity(ctx context.Context) *Identity {
	roles, direct := s.groupGrants(ctx, []string{s.tokenGroup})
	if roles == nil {
		roles = []Role{}
	}
	groups := []string{}
	if strings.TrimSpace(s.tokenGroup) != "" {
		groups = append(groups, s.tokenGroup)
	}
	return &Identity{
		Subject:     "token",
		Username:    "token",
		Provider:    "token",
		Groups:      groups,
		Roles:       roles,
		Permissions: s.permissionsWithDirect(roles, direct),
		groupPerms:  direct,
	}
}

// LocalIdentity is the identity of the env-configured password user (admin).
func (s *Service) LocalIdentity() *Identity {
	roles := []Role{RoleAdmin}
	return &Identity{
		Subject:     "local:" + s.username,
		Username:    s.username,
		Email:       s.email,
		DisplayName: s.displayName,
		FirstName:   s.firstName,
		LastName:    s.lastName,
		Title:       s.title,
		Bio:         s.bio,
		ShowConsole: s.showConsole,
		Provider:    "local",
		Roles:       roles,
		Permissions: s.effectivePermissions(roles),
	}
}

// externalIdentity builds an identity for an external directory provider
// (OIDC or LDAP). Directory groups listed in the group mapping resolve to
// managed groups whose roles and direct permissions apply; users whose
// groups grant nothing fall back to the default group.
func (s *Service) externalIdentity(ctx context.Context, subject, provider, username, email string, groups []string) *Identity {
	allGroups := append([]string(nil), groups...)
	seen := make(map[string]bool, len(allGroups))
	for _, g := range allGroups {
		seen[g] = true
	}
	localGroups := s.mappedLocalGroups(groups)
	for _, g := range localGroups {
		if !seen[g] {
			seen[g] = true
			allGroups = append(allGroups, g)
		}
	}
	roles, direct := s.groupGrants(ctx, localGroups)
	if len(roles) == 0 && len(direct) == 0 && strings.TrimSpace(s.defaultGroup) != "" {
		if !seen[s.defaultGroup] {
			allGroups = append(allGroups, s.defaultGroup)
		}
		roles, direct = s.groupGrants(ctx, []string{s.defaultGroup})
	}
	if roles == nil {
		roles = []Role{}
	}
	return &Identity{
		Subject:     subject,
		Username:    username,
		Email:       email,
		Provider:    provider,
		Groups:      allGroups,
		Roles:       roles,
		Permissions: s.permissionsWithDirect(roles, direct),
		groupPerms:  direct,
	}
}

// NewLDAPIdentity builds an identity from a verified directory entry,
// resolving groups to roles/permissions (same mapping as OIDC).
func (s *Service) NewLDAPIdentity(ctx context.Context, dn, username, email string, groups []string, displayName, firstName, lastName, title string) *Identity {
	id := s.externalIdentity(ctx, "ldap:"+dn, "ldap", username, email, groups)
	id.DisplayName = displayName
	id.FirstName = firstName
	id.LastName = lastName
	id.Title = title
	return id
}

// NewOIDCIdentity builds an identity from verified OIDC claims, resolving
// groups to roles/permissions (including mapped local groups).
func (s *Service) NewOIDCIdentity(ctx context.Context, subject, username, email string, groups []string) *Identity {
	return s.externalIdentity(ctx, subject, "oidc", username, email, groups)
}

// PasswordEnabled reports whether password login is configured
// (env local user or any managed database user).
func (s *Service) PasswordEnabled() bool {
	return s != nil && (s.passwordHash != nil || s.managedHasUsers.Load())
}

// HasToken reports whether a bearer token is configured.
func (s *Service) HasToken() bool {
	return s != nil && s.hasToken
}
