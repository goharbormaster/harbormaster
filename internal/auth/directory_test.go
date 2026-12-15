package auth

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
	"github.com/goharbormaster/harbormaster/internal/storage"
)

func newDirectoryTestService(t *testing.T, extra func(*config.Config)) *Service {
	t.Helper()
	cfg := config.Config{
		DataDir:      t.TempDir(),
		AuthUsername: "admin",
		AuthPassword: "env-admin-password",
		ViewerGroups: []string{"hm-viewers"},
	}
	if extra != nil {
		extra(&cfg)
	}
	svc, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func mustGroup(t *testing.T, svc *Service, ctx context.Context, in GroupInput) {
	t.Helper()
	if _, err := svc.CreateGroup(ctx, in); err != nil {
		t.Fatalf("create group %q: %v", in.Name, err)
	}
}

func mustUser(t *testing.T, svc *Service, ctx context.Context, in UserInput) (id string) {
	t.Helper()
	u, err := svc.CreateUser(ctx, in)
	if err != nil {
		t.Fatalf("create user %q: %v", in.Username, err)
	}
	return u.ID
}

func TestEnsureBuiltinGroups(t *testing.T) {
	svc := newDirectoryTestService(t, nil)
	ctx := context.Background()

	// A pre-existing group named "operator" with custom grants must
	// survive seeding untouched.
	mustGroup(t, svc, ctx, GroupInput{Name: "operator", Description: "Custom", Roles: []string{"viewer"}})

	if err := svc.EnsureBuiltinGroups(ctx); err != nil {
		t.Fatalf("EnsureBuiltinGroups: %v", err)
	}
	// Idempotent second run.
	if err := svc.EnsureBuiltinGroups(ctx); err != nil {
		t.Fatalf("EnsureBuiltinGroups (second run): %v", err)
	}

	admin, err := svc.GetGroup(ctx, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if len(admin.Roles) != 1 || admin.Roles[0] != "admin" {
		t.Errorf("admin group roles = %v, want [admin]", admin.Roles)
	}
	op, err := svc.GetGroup(ctx, "operator")
	if err != nil {
		t.Fatal(err)
	}
	if op.Description != "Custom" || len(op.Roles) != 1 || op.Roles[0] != "viewer" {
		t.Errorf("pre-existing operator group was overwritten: %+v", op)
	}
	usr, err := svc.GetGroup(ctx, "user")
	if err != nil {
		t.Fatal(err)
	}
	if len(usr.Roles) != 1 || usr.Roles[0] != "viewer" {
		t.Errorf("user group roles = %v, want [viewer]", usr.Roles)
	}
}

func TestManagedUserLifecycleAndLogin(t *testing.T) {
	svc := newDirectoryTestService(t, nil)
	ctx := context.Background()
	mustGroup(t, svc, ctx, GroupInput{Name: "ops", Description: "Operators", Roles: []string{"operator"}})

	uid := mustUser(t, svc, ctx, UserInput{
		Username: "jdoe", Email: "jdoe@example.com", Password: "correct-horse-1",
		DisplayName: "Jane Doe", Groups: []string{"ops"},
	})

	// Served views never carry the password hash.
	u, err := svc.GetUser(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if u.PasswordHash != "" {
		t.Error("password hash must be stripped from served users")
	}
	list, err := svc.ListUsers(ctx)
	if err != nil || len(list) != 1 || list[0].PasswordHash != "" {
		t.Errorf("ListUsers = %+v, %v", list, err)
	}

	// Login by username and by email (case-insensitive).
	for _, identifier := range []string{"jdoe", "JDOE", "jdoe@example.com"} {
		identity, err := svc.AuthenticateManagedUser(ctx, identifier, "correct-horse-1")
		if err != nil {
			t.Fatalf("authenticate %q: %v", identifier, err)
		}
		if identity == nil {
			t.Fatalf("authenticate %q: nil identity", identifier)
		}
		if identity.Provider != "managed" || identity.Subject != ManagedSubject(uid) ||
			identity.DisplayName != "Jane Doe" {
			t.Errorf("identity = %+v", identity)
		}
		if !identity.HasPermission(PermClustersDeploy) || identity.HasPermission(PermUsersWrite) {
			t.Errorf("operator permissions wrong: %v", identity.Permissions)
		}
		if len(identity.Groups) != 1 || identity.Groups[0] != "ops" {
			t.Errorf("groups = %v", identity.Groups)
		}
	}

	// Wrong password for a known user is terminal; unknown identifiers
	// fall through (nil, nil) so other providers can try.
	if _, err := svc.AuthenticateManagedUser(ctx, "jdoe", "wrong-password"); !errors.Is(err, ErrManagedCredentials) {
		t.Errorf("wrong password err = %v, want ErrManagedCredentials", err)
	}
	if identity, err := svc.AuthenticateManagedUser(ctx, "nobody", "whatever-123"); identity != nil || err != nil {
		t.Errorf("unknown identifier = %v, %v; want nil, nil", identity, err)
	}

	// Disabled account.
	if _, err := svc.UpdateUser(ctx, uid, UserInput{
		Username: "jdoe", Email: "jdoe@example.com", Groups: []string{"ops"}, Disabled: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AuthenticateManagedUser(ctx, "jdoe", "correct-horse-1"); !errors.Is(err, ErrManagedUserDisabled) {
		t.Errorf("disabled login err = %v, want ErrManagedUserDisabled", err)
	}
}

func TestManagedUserValidationAndConflicts(t *testing.T) {
	svc := newDirectoryTestService(t, nil)
	ctx := context.Background()
	mustGroup(t, svc, ctx, GroupInput{Name: "ops", Roles: []string{"viewer"}})
	mustUser(t, svc, ctx, UserInput{Username: "jdoe", Email: "jdoe@example.com", Password: "correct-horse-1", Groups: []string{"ops"}})

	cases := []struct {
		name string
		in   UserInput
		want error
	}{
		{"duplicate username", UserInput{Username: "JDOE", Password: "correct-horse-2"}, ErrUserConflict},
		{"duplicate email", UserInput{Username: "other", Email: "JDoe@Example.com", Password: "correct-horse-2"}, ErrUserConflict},
		{"env username reserved", UserInput{Username: "admin", Password: "correct-horse-2"}, ErrValidation},
		{"short password", UserInput{Username: "shorty", Password: "short"}, ErrValidation},
		{"missing password", UserInput{Username: "nopass"}, ErrValidation},
		{"invalid username", UserInput{Username: "bad name!", Password: "correct-horse-2"}, ErrValidation},
		{"invalid email", UserInput{Username: "mailbad", Email: "not-an-email", Password: "correct-horse-2"}, ErrValidation},
		{"unknown group", UserInput{Username: "orphan", Password: "correct-horse-2", Groups: []string{"ghosts"}}, ErrValidation},
	}
	for _, tc := range cases {
		if _, err := svc.CreateUser(ctx, tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", tc.name, err, tc.want)
		}
	}

	// Group validation.
	if _, err := svc.CreateGroup(ctx, GroupInput{Name: "ops", Roles: []string{"viewer"}}); !errors.Is(err, ErrGroupConflict) {
		t.Errorf("duplicate group err = %v, want ErrGroupConflict", err)
	}
	if _, err := svc.CreateGroup(ctx, GroupInput{Name: "badrole", Roles: []string{"superuser"}}); !errors.Is(err, ErrValidation) {
		t.Errorf("unknown role err = %v, want ErrValidation", err)
	}
	if _, err := svc.CreateGroup(ctx, GroupInput{Name: "bad name"}); !errors.Is(err, ErrValidation) {
		t.Errorf("bad group name err = %v, want ErrValidation", err)
	}
}

func TestManagedUserSettingsGroupMapping(t *testing.T) {
	// DB group named like a settings-mapped group (no stored roles):
	// the env/settings mapping still applies by name.
	svc := newDirectoryTestService(t, nil)
	ctx := context.Background()
	mustGroup(t, svc, ctx, GroupInput{Name: "hm-viewers"})
	mustUser(t, svc, ctx, UserInput{
		Username: "vicky", Password: "correct-horse-1", Groups: []string{"hm-viewers"},
	})
	identity, err := svc.AuthenticateManagedUser(ctx, "vicky", "correct-horse-1")
	if err != nil || identity == nil {
		t.Fatalf("authenticate: %v %v", identity, err)
	}
	if !identity.HasPermission(PermClustersRead) || identity.HasPermission(PermClustersDeploy) {
		t.Errorf("settings-mapped viewer permissions wrong: %v", identity.Permissions)
	}
}

func TestManagedGroupDeleteStripsMemberships(t *testing.T) {
	svc := newDirectoryTestService(t, nil)
	ctx := context.Background()
	mustGroup(t, svc, ctx, GroupInput{Name: "ops", Roles: []string{"operator"}})
	uid := mustUser(t, svc, ctx, UserInput{
		Username: "jdoe", Password: "correct-horse-1", Groups: []string{"ops"},
	})

	if err := svc.DeleteGroup(ctx, "ops"); err != nil {
		t.Fatal(err)
	}
	u, err := svc.GetUser(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if len(u.Groups) != 0 {
		t.Errorf("memberships after group delete = %v, want none", u.Groups)
	}
	identity, err := svc.AuthenticateManagedUser(ctx, "jdoe", "correct-horse-1")
	if err != nil || identity == nil {
		t.Fatalf("authenticate after group delete: %v %v", identity, err)
	}
	if identity.HasPermission(PermClustersDeploy) {
		t.Error("roles must be gone after group deletion")
	}
	if err := svc.DeleteGroup(ctx, "ops"); !errors.Is(err, storage.ErrGroupNotFound) {
		t.Errorf("second delete err = %v, want ErrGroupNotFound", err)
	}
}

func TestManagedUserTokenLinkage(t *testing.T) {
	svc := newDirectoryTestService(t, nil)
	ctx := context.Background()
	mustGroup(t, svc, ctx, GroupInput{Name: "ops", Roles: []string{"operator"}})
	uid := mustUser(t, svc, ctx, UserInput{
		Username: "jdoe", Password: "correct-horse-1", Groups: []string{"ops"},
	})
	identity, err := svc.AuthenticateManagedUser(ctx, "jdoe", "correct-horse-1")
	if err != nil {
		t.Fatal(err)
	}

	plaintext, meta, err := svc.CreatePersonalToken(ctx, *identity, "laptop")
	if err != nil {
		t.Fatal(err)
	}
	if meta.UserID != uid || !strings.HasPrefix(meta.Subject, "user:") {
		t.Errorf("token meta = %+v, want userId %q", meta, uid)
	}
	if got, ok := svc.IdentityForToken(ctx, plaintext); !ok || got == nil || !got.HasPermission(PermClustersDeploy) {
		t.Errorf("token identity = %+v ok=%v", got, ok)
	}

	// Membership change applies to the live token (fresh resolution).
	if _, err := svc.UpdateUser(ctx, uid, UserInput{Username: "jdoe"}); err != nil {
		t.Fatal(err)
	}
	if got, ok := svc.IdentityForToken(ctx, plaintext); !ok || got.HasPermission(PermClustersDeploy) {
		t.Errorf("token after group removal = %+v ok=%v, want no operator perms", got, ok)
	}

	// Admin revoke scoped to the owning user.
	if revoked, err := svc.RevokeTokenForUser(ctx, "someone-else", meta.ID); revoked || err != nil {
		t.Errorf("revoke for wrong user = %v, %v", revoked, err)
	}
	if revoked, err := svc.RevokeTokenForUser(ctx, uid, meta.ID); !revoked || err != nil {
		t.Fatalf("revoke for owner = %v, %v", revoked, err)
	}
	if _, ok := svc.IdentityForToken(ctx, plaintext); ok {
		t.Error("revoked managed token must not authenticate")
	}

	// Disabling the account kills fresh tokens.
	identity2, err := svc.AuthenticateManagedUser(ctx, "jdoe", "correct-horse-1")
	if err != nil {
		t.Fatal(err)
	}
	plaintext2, _, err := svc.CreatePersonalToken(ctx, *identity2, "second")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateUser(ctx, uid, UserInput{Username: "jdoe", Disabled: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok := svc.IdentityForToken(ctx, plaintext2); ok {
		t.Error("token of disabled user must not authenticate")
	}

	// Self-delete refused; admin delete revokes remaining tokens.
	if err := svc.DeleteUser(ctx, ManagedSubject(uid), uid); !errors.Is(err, ErrValidation) {
		t.Errorf("self-delete err = %v, want ErrValidation", err)
	}
	if err := svc.DeleteUser(ctx, "", uid); err != nil {
		t.Fatalf("delete user: %v", err)
	}
	if _, ok := svc.IdentityForToken(ctx, plaintext2); ok {
		t.Error("token of deleted user must not authenticate")
	}
	if _, err := svc.GetUser(ctx, uid); !errors.Is(err, storage.ErrUserNotFound) {
		t.Errorf("GetUser after delete err = %v, want ErrUserNotFound", err)
	}
}

func TestManagedUserSelfProfileUpdate(t *testing.T) {
	svc := newDirectoryTestService(t, nil)
	ctx := context.Background()
	mustGroup(t, svc, ctx, GroupInput{Name: "ops", Roles: []string{"viewer"}})
	uid := mustUser(t, svc, ctx, UserInput{
		Username: "jdoe", Email: "jdoe@example.com", Password: "correct-horse-1", Groups: []string{"ops"},
	})
	mustUser(t, svc, ctx, UserInput{Username: "other", Email: "other@example.com", Password: "correct-horse-1"})

	updated, err := svc.UpdateManagedProfile(ctx, uid, ProfileInput{
		Email: "jane@example.com", DisplayName: "Jane D.", Title: "SRE",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Email != "jane@example.com" || updated.DisplayName != "Jane D." || updated.Title != "SRE" {
		t.Errorf("updated profile = %+v", updated)
	}
	if len(updated.Groups) != 1 || updated.Groups[0] != "ops" || updated.PasswordHash != "" {
		t.Errorf("profile update must preserve groups and strip hash: %+v", updated)
	}
	// Password still works; login by the new email works.
	if identity, err := svc.AuthenticateManagedUser(ctx, "jane@example.com", "correct-horse-1"); identity == nil || err != nil {
		t.Errorf("login by new email = %v, %v", identity, err)
	}
	// Email collisions with other managed users are refused.
	if _, err := svc.UpdateManagedProfile(ctx, uid, ProfileInput{Email: "other@example.com"}); !errors.Is(err, ErrUserConflict) {
		t.Errorf("email collision err = %v, want ErrUserConflict", err)
	}
}

func TestManagedGroupDirectPermissions(t *testing.T) {
	svc := newDirectoryTestService(t, nil)
	ctx := context.Background()
	mustGroup(t, svc, ctx, GroupInput{Name: "readers", Permissions: []string{"clusters:read", "jobs:cancel"}})
	mustGroup(t, svc, ctx, GroupInput{Name: "superusers", Permissions: []string{"*"}})
	mustUser(t, svc, ctx, UserInput{
		Username: "reader1", Password: "correct-horse-1", Groups: []string{"readers"},
	})
	mustUser(t, svc, ctx, UserInput{
		Username: "super1", Password: "correct-horse-1", Groups: []string{"superusers"},
	})

	reader, err := svc.AuthenticateManagedUser(ctx, "reader1", "correct-horse-1")
	if err != nil || reader == nil {
		t.Fatalf("authenticate reader: %v %v", reader, err)
	}
	if !reader.HasPermission(PermClustersRead) || !reader.HasPermission(PermJobsCancel) {
		t.Errorf("direct perms missing: %v", reader.Permissions)
	}
	if reader.HasPermission(PermClustersDeploy) || reader.HasPermission(PermSettingsWrite) {
		t.Errorf("direct perms too broad: %v", reader.Permissions)
	}
	if len(reader.Roles) != 0 {
		t.Errorf("reader roles = %v, want none (direct perms only)", reader.Roles)
	}

	super, err := svc.AuthenticateManagedUser(ctx, "super1", "correct-horse-1")
	if err != nil || super == nil {
		t.Fatalf("authenticate super: %v %v", super, err)
	}
	if !super.HasPermission(PermSettingsWrite) || !super.HasPermission(PermUsersWrite) {
		t.Errorf("wildcard group perms must grant everything: %v", super.Permissions)
	}

	if _, err := svc.CreateGroup(ctx, GroupInput{Name: "badperm", Permissions: []string{"clusters:fly"}}); !errors.Is(err, ErrValidation) {
		t.Errorf("unknown permission err = %v, want ErrValidation", err)
	}
}

func TestManagedAuthEnabledGate(t *testing.T) {
	// No env credentials at all: auth stays disabled until the first
	// managed user exists (credential-less first run / bootstrap).
	svc, err := New(config.Config{DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if svc.Enabled() {
		t.Fatal("auth must start disabled with no credentials and no managed users")
	}
	if svc.PasswordEnabled() {
		t.Fatal("password login must start disabled")
	}
	uid := mustUser(t, svc, ctx, UserInput{Username: "first", Password: "correct-horse-1"})
	if !svc.Enabled() || !svc.PasswordEnabled() {
		t.Error("auth must enable once a managed user exists")
	}
	if err := svc.DeleteUser(ctx, "", uid); err != nil {
		t.Fatal(err)
	}
	if svc.Enabled() {
		t.Error("auth must disable again when the last managed user is deleted")
	}
}

func TestManagedUserUpdatePassword(t *testing.T) {
	svc := newDirectoryTestService(t, nil)
	ctx := context.Background()
	uid := mustUser(t, svc, ctx, UserInput{Username: "jdoe", Password: "correct-horse-1"})

	// Empty password on update keeps the current one.
	if _, err := svc.UpdateUser(ctx, uid, UserInput{Username: "jdoe", DisplayName: "JD"}); err != nil {
		t.Fatal(err)
	}
	if identity, err := svc.AuthenticateManagedUser(ctx, "jdoe", "correct-horse-1"); identity == nil || err != nil {
		t.Errorf("kept password login = %v, %v", identity, err)
	}

	// Provided password replaces it.
	if _, err := svc.UpdateUser(ctx, uid, UserInput{Username: "jdoe", Password: "new-password-2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AuthenticateManagedUser(ctx, "jdoe", "correct-horse-1"); !errors.Is(err, ErrManagedCredentials) {
		t.Errorf("old password err = %v, want ErrManagedCredentials", err)
	}
	if identity, err := svc.AuthenticateManagedUser(ctx, "jdoe", "new-password-2"); identity == nil || err != nil {
		t.Errorf("new password login = %v, %v", identity, err)
	}
}
