package auth

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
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
	RoleAdmin    Role = "admin"
	RoleOperator Role = "operator"
	RoleViewer   Role = "viewer"
)

// builtinRolePermissions returns the preset roles:
//
//   - admin: everything ("*")
//   - operator: day-2 operations (deploy/power/settings/nodes/
//     resources write/app install+uninstall/bare-metal inventory)
//     but not kubeconfig download, catalog upload, plugin
//     management, global settings, or server shutdown
//   - viewer: read-only (incl. domains and job history)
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

// parseGroupRoles parses HARBORMASTER_GROUP_ROLES_JSON ({"group":["role"]}).
func parseGroupRoles(raw string) (map[string][]Role, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var parsed map[string][]string
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return nil, fmt.Errorf("parse HARBORMASTER_GROUP_ROLES_JSON: %w", err)
	}
	out := make(map[string][]Role, len(parsed))
	for group, roles := range parsed {
		list := make([]Role, 0, len(roles))
		for _, r := range roles {
			if role := Role(strings.TrimSpace(r)); role != "" {
				list = append(list, role)
			}
		}
		out[group] = list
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

// RolesForGroups maps external group names to roles (union, input order,
// de-duplicated). Unmapped groups yield the configured default role, if any.
func (s *Service) RolesForGroups(groups []string) []Role {
	var out []Role
	seen := make(map[Role]bool)
	for _, g := range groups {
		for _, role := range s.groupRoles[g] {
			if !seen[role] {
				seen[role] = true
				out = append(out, role)
			}
		}
	}
	if len(out) == 0 && s.defaultRole != "" {
		out = append(out, s.defaultRole)
	}
	if out == nil {
		out = []Role{}
	}
	return out
}

// TokenIdentity is the identity presented by the static bearer token.
func (s *Service) TokenIdentity() *Identity {
	roles := []Role{s.tokenRole}
	return &Identity{
		Subject:     "token",
		Username:    "token",
		Provider:    "token",
		Roles:       roles,
		Permissions: s.effectivePermissions(roles),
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

// NewLDAPIdentity builds an identity from a verified directory entry,
// resolving groups to roles/permissions (same mapping as OIDC).
func (s *Service) NewLDAPIdentity(dn, username, email string, groups []string, displayName, firstName, lastName, title string) *Identity {
	roles := s.RolesForGroups(groups)
	return &Identity{
		Subject:     "ldap:" + dn,
		Username:    username,
		Email:       email,
		DisplayName: displayName,
		FirstName:   firstName,
		LastName:    lastName,
		Title:       title,
		Provider:    "ldap",
		Groups:      append([]string(nil), groups...),
		Roles:       roles,
		Permissions: s.effectivePermissions(roles),
	}
}

// NewOIDCIdentity builds an identity from verified OIDC claims, resolving
// groups to roles/permissions.
func (s *Service) NewOIDCIdentity(subject, username, email string, groups []string) *Identity {
	roles := s.RolesForGroups(groups)
	return &Identity{
		Subject:     subject,
		Username:    username,
		Email:       email,
		Provider:    "oidc",
		Groups:      append([]string(nil), groups...),
		Roles:       roles,
		Permissions: s.effectivePermissions(roles),
	}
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
