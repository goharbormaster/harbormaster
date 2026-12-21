package auth

import (
	"context"
	"slices"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
)

func mustService(t *testing.T, cfg config.Config) *Service {
	t.Helper()
	if cfg.DataDir == "" {
		cfg.DataDir = t.TempDir()
	}
	if cfg.AuthToken == "" {
		cfg.AuthToken = "test-token"
	}
	svc, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestBuiltinRolePermissions(t *testing.T) {
	svc := mustService(t, config.Config{})

	viewer := svc.NewOIDCIdentity(context.Background(), "s", "v", "", nil)
	// No groups and no default role -> no permissions at all.
	if len(viewer.Roles) != 0 || len(viewer.Permissions) != 0 {
		t.Errorf("unmapped identity should have no roles/permissions: %+v", viewer)
	}

	svcViewer := mustService(t, config.Config{GroupMappings: []config.GroupMapping{{External: "viewers", Local: "viewers"}}})
	if _, err := svcViewer.CreateGroup(context.Background(), GroupInput{Name: "viewers", Roles: []string{"viewer"}}); err != nil {
		t.Fatal(err)
	}
	v := svcViewer.NewOIDCIdentity(context.Background(), "s", "v", "", []string{"viewers"})
	if !v.HasPermission(PermClustersRead) || !v.HasPermission(PermResourcesRead) {
		t.Error("viewer must have read permissions")
	}
	if !v.HasPermission(PermJobsRead) || !v.HasPermission(PermDomainsRead) {
		t.Error("viewer must have jobs:read and domains:read")
	}
	if v.HasPermission(PermClustersCreate) || v.HasPermission(PermClustersDeploy) || v.HasPermission(PermDrydocksManage) {
		t.Error("viewer must not have write/deploy permissions")
	}
	if v.HasPermission(PermBareMetalRead) || v.HasPermission(PermBareMetalWrite) {
		t.Error("viewer must not have bare-metal inventory permissions")
	}

	svcOp := mustService(t, config.Config{GroupMappings: []config.GroupMapping{{External: "ops", Local: "ops"}}})
	if _, err := svcOp.CreateGroup(context.Background(), GroupInput{Name: "ops", Roles: []string{"operator"}}); err != nil {
		t.Fatal(err)
	}
	op := svcOp.NewOIDCIdentity(context.Background(), "s", "o", "", []string{"ops"})
	for _, p := range []Permission{PermClustersDeploy, PermClustersPower, PermNodesManage, PermResourcesWrite, PermAppsInstall, PermJobsRead, PermJobsCancel, PermDomainsRead, PermBareMetalRead, PermBareMetalWrite} {
		if !op.HasPermission(p) {
			t.Errorf("operator missing %q", p)
		}
	}
	for _, p := range []Permission{PermClustersKubeconfig, PermDrydocksManage, PermAppsCatalog, PermServerShutdown} {
		if op.HasPermission(p) {
			t.Errorf("operator must not have %q", p)
		}
	}

	admin := svc.LocalIdentity()
	for _, p := range AllPermissions {
		if !admin.HasPermission(p) {
			t.Errorf("admin missing %q", p)
		}
	}
}

func TestBarrelmenScopedPermissionImplication(t *testing.T) {
	// Global barrelmen write implies every scoped barrelmen grant;
	// global read implies scoped reads; a scoped write implies its
	// scoped read — but scoped grants never imply the global ones.
	global := &Identity{Permissions: []Permission{PermBarrelmenWrite}}
	for _, p := range []Permission{PermBarrelmenClusterWrite, PermBarrelmenDomainWrite, PermBarrelmenClusterRead, PermBarrelmenDomainRead} {
		if !global.HasPermission(p) {
			t.Errorf("barrelmen:write must imply %q", p)
		}
	}
	reader := &Identity{Permissions: []Permission{PermBarrelmenRead}}
	if !reader.HasPermission(PermBarrelmenClusterRead) || !reader.HasPermission(PermBarrelmenDomainRead) {
		t.Error("barrelmen:read must imply scoped reads")
	}
	if reader.HasPermission(PermBarrelmenClusterWrite) || reader.HasPermission(PermBarrelmenDomainWrite) {
		t.Error("barrelmen:read must not imply scoped writes")
	}
	clusterWriter := &Identity{Permissions: []Permission{PermBarrelmenClusterWrite}}
	if !clusterWriter.HasPermission(PermBarrelmenClusterRead) {
		t.Error("cluster write must imply cluster read")
	}
	if !clusterWriter.HasPermission(PermBarrelmenRead) {
		t.Error("cluster barrelmen access must imply the barrelman catalog read")
	}
	if clusterWriter.HasPermission(PermBarrelmenDomainRead) || clusterWriter.HasPermission(PermBarrelmenWrite) {
		t.Error("cluster write must not imply domain/global barrelmen write permissions")
	}
}

func TestCustomRoles(t *testing.T) {
	svc := mustService(t, config.Config{
		RolesJSON:     `{"auditor":["clusters:read","apps:read","drydocks:read"]}`,
		GroupMappings: []config.GroupMapping{{External: "auditors", Local: "auditors"}},
	})
	ctx := context.Background()
	if _, err := svc.CreateGroup(ctx, GroupInput{Name: "auditors", Roles: []string{"auditor"}}); err != nil {
		t.Fatal(err)
	}
	id := svc.NewOIDCIdentity(ctx, "s", "a", "", []string{"auditors"})
	if !slices.Contains(id.Roles, Role("auditor")) {
		t.Fatalf("custom role not assigned: %v", id.Roles)
	}
	if !id.HasPermission(PermClustersRead) || id.HasPermission(PermClustersDeploy) {
		t.Errorf("custom role permissions wrong: %v", id.Permissions)
	}
}

func TestLegacyPermissionNamesNotRecognized(t *testing.T) {
	// Retired names (clusters:clean, deployers:*) are not aliased:
	// they are unknown permissions and grant nothing.
	svc := mustService(t, config.Config{})
	id := &Identity{Permissions: []Permission{"clusters:clean"}}
	if id.HasPermission(PermClustersDeploy) {
		t.Errorf("retired clusters:clean must not grant clusters:deploy, got %v", id.Permissions)
	}
	if knownPermission("clusters:clean") || knownPermission("deployers:read") || knownPermission("deployers:manage") {
		t.Error("legacy permission names must not be known permissions")
	}
	direct := svc.permissionsWithDirect(nil, []Permission{"clusters:clean"})
	if slices.Contains(direct, PermClustersDeploy) {
		t.Errorf("direct legacy grant resolved to deploy: %v", direct)
	}
}

func TestRBACConfigValidationErrors(t *testing.T) {
	tests := []struct {
		name string
		cfg  config.Config
	}{
		{"unknown permission", config.Config{RolesJSON: `{"x":["clusters:fly"]}`}},
		{"invalid roles json", config.Config{RolesJSON: `{`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.cfg.DataDir = t.TempDir()
			if _, err := New(tt.cfg); err == nil {
				t.Error("want startup error, got nil")
			}
		})
	}
}

func TestDefaultGroupFallback(t *testing.T) {
	svc := mustService(t, config.Config{DefaultGroup: "viewers"})
	ctx := context.Background()
	if _, err := svc.CreateGroup(ctx, GroupInput{Name: "viewers", Roles: []string{"viewer"}}); err != nil {
		t.Fatal(err)
	}
	id := svc.NewOIDCIdentity(ctx, "s", "u", "", []string{"unmapped-group"})
	if !slices.Contains(id.Roles, RoleViewer) {
		t.Errorf("default group not applied: %v", id.Roles)
	}
	if !id.HasPermission(PermClustersRead) {
		t.Error("default viewer group must grant read")
	}
}

func TestOIDCGroupMappingToLocalGroup(t *testing.T) {
	ctx := context.Background()
	svc := mustService(t, config.Config{
		GroupMappings: []config.GroupMapping{{External: "keycloak-admins", Local: "platform-admins"}},
	})
	if _, err := svc.CreateGroup(ctx, GroupInput{
		Name:        "platform-admins",
		Roles:       []string{"operator"},
		Permissions: []string{"clusters:read"},
	}); err != nil {
		t.Fatal(err)
	}
	id := svc.NewOIDCIdentity(ctx, "s", "u", "", []string{"keycloak-admins"})
	if !slices.Contains(id.Roles, RoleOperator) {
		t.Errorf("mapped local group role missing: %v", id.Roles)
	}
	if !id.HasPermission(PermClustersDeploy) {
		t.Error("mapped local group role must grant deploy")
	}
	if !id.HasPermission(PermClustersRead) {
		t.Error("mapped local group direct permission missing")
	}
	if !slices.Contains(id.Groups, "platform-admins") {
		t.Errorf("mapped local group absent from identity groups: %v", id.Groups)
	}

	// The same external group grants nothing without the mapping.
	plain := mustService(t, config.Config{})
	pid := plain.NewOIDCIdentity(ctx, "s", "u", "", []string{"keycloak-admins"})
	if len(pid.Roles) != 0 || len(pid.Permissions) != 0 {
		t.Errorf("unmapped group should grant nothing: roles=%v perms=%v", pid.Roles, pid.Permissions)
	}
}

func TestTokenGroupConfigurable(t *testing.T) {
	svc := mustService(t, config.Config{TokenGroup: "viewers"})
	ctx := context.Background()
	if _, err := svc.CreateGroup(ctx, GroupInput{Name: "viewers", Roles: []string{"viewer"}}); err != nil {
		t.Fatal(err)
	}
	id := svc.TokenIdentity(ctx)
	if id.Provider != "token" || !slices.Contains(id.Roles, RoleViewer) {
		t.Errorf("token identity wrong: %+v", id)
	}
	if id.HasPermission(PermClustersDeploy) {
		t.Error("viewer token must not deploy")
	}
}

func TestNilIdentityHasNoPermissions(t *testing.T) {
	var id *Identity
	if id.HasPermission(PermClustersRead) {
		t.Error("nil identity must have no permissions")
	}
}
