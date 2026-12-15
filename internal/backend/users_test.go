package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
)

type userJSON struct {
	ID       string   `json:"id"`
	Username string   `json:"username"`
	Email    string   `json:"email"`
	Groups   []string `json:"groups"`
	Disabled bool     `json:"disabled"`
}

func loginCookies(t *testing.T, handler http.Handler, body string) []*http.Cookie {
	t.Helper()
	rec := doReq(handler, http.MethodPost, "/api/auth/login", body,
		map[string]string{"Content-Type": "application/json"}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s = %d %s", body, rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatal("login set no cookies")
	}
	return cookies
}

func postJSON(t *testing.T, handler http.Handler, path, body string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return doReq(handler, http.MethodPost, path, body,
		map[string]string{"Content-Type": "application/json"}, cookies)
}

func TestManagedDirectoryFlow(t *testing.T) {
	handler := newAuthTestServer(t)

	// Anonymous cannot list users.
	rec := doReq(handler, http.MethodGet, "/api/users", "", nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous list users = %d, want 401", rec.Code)
	}

	admin := adminCookies(t, handler)
	jsonH := map[string]string{"Content-Type": "application/json"}

	// Create a group with the operator role.
	rec = postJSON(t, handler, "/api/groups", `{"name":"ops","description":"Operators","roles":["operator"]}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create group = %d %s", rec.Code, rec.Body.String())
	}
	// Duplicate group -> 409; unknown role -> 400.
	rec = postJSON(t, handler, "/api/groups", `{"name":"ops","roles":[]}`, admin)
	if rec.Code != http.StatusConflict {
		t.Errorf("duplicate group = %d, want 409", rec.Code)
	}
	rec = postJSON(t, handler, "/api/groups", `{"name":"badrole","roles":["superuser"]}`, admin)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("group with unknown role = %d, want 400", rec.Code)
	}

	// Create a managed user; response must not leak password material.
	rec = postJSON(t, handler, "/api/users",
		`{"username":"jdoe","email":"jdoe@example.com","password":"correct-horse-1","displayName":"Jane Doe","groups":["ops"]}`,
		admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create user = %d %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if strings.Contains(body, "passwordHash") || strings.Contains(body, "correct-horse-1") {
		t.Errorf("user response leaked password material: %s", body)
	}
	var created userJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.Username != "jdoe" {
		t.Fatalf("created user = %+v", created)
	}

	// Duplicate username -> 409; short password -> 400; unknown group -> 400.
	rec = postJSON(t, handler, "/api/users", `{"username":"jdoe","password":"correct-horse-2"}`, admin)
	if rec.Code != http.StatusConflict {
		t.Errorf("duplicate user = %d, want 409", rec.Code)
	}
	rec = postJSON(t, handler, "/api/users", `{"username":"shorty","password":"short"}`, admin)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("short password user = %d, want 400", rec.Code)
	}
	rec = postJSON(t, handler, "/api/users", `{"username":"orphan","password":"correct-horse-2","groups":["ghosts"]}`, admin)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("unknown-group user = %d, want 400", rec.Code)
	}

	// The managed user logs in with their own password and gets the
	// operator role via group membership.
	jdoe := loginCookies(t, handler, `{"username":"jdoe","password":"correct-horse-1"}`)
	rec = doReq(handler, http.MethodGet, "/api/auth/me", "", nil, jdoe)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"provider":"managed"`) ||
		!strings.Contains(rec.Body.String(), `"operator"`) {
		t.Fatalf("managed /me = %d %s", rec.Code, rec.Body.String())
	}
	// Operators lack users:read.
	rec = doReq(handler, http.MethodGet, "/api/users", "", nil, jdoe)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("operator list users = %d, want 403", rec.Code)
	}

	// Managed user mints a personal token linked to their user record.
	rec = postJSON(t, handler, "/api/auth/tokens", `{"label":"cli"}`, jdoe)
	if rec.Code != http.StatusCreated {
		t.Fatalf("managed mint token = %d %s", rec.Code, rec.Body.String())
	}
	var mint struct {
		Token  string `json:"token"`
		ID     string `json:"id"`
		UserID string `json:"userId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &mint); err != nil {
		t.Fatal(err)
	}
	if mint.UserID != created.ID {
		t.Errorf("token userId = %q, want %q", mint.UserID, created.ID)
	}
	rec = doReq(handler, http.MethodGet, "/api/clusters", "",
		map[string]string{"Authorization": "Bearer " + mint.Token}, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("managed token clusters = %d, want 200", rec.Code)
	}

	// Admin lists and revokes the user's tokens (users:read/write).
	rec = doReq(handler, http.MethodGet, "/api/users/"+created.ID+"/tokens", "", jsonH, admin)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), mint.ID) {
		t.Fatalf("admin list user tokens = %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(handler, http.MethodDelete, "/api/users/"+created.ID+"/tokens/"+mint.ID, "", nil, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin revoke user token = %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(handler, http.MethodGet, "/api/clusters", "",
		map[string]string{"Authorization": "Bearer " + mint.Token}, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("revoked managed token = %d, want 401", rec.Code)
	}

	// Disabling the account blocks password login (403).
	rec = doReq(handler, http.MethodPut, "/api/users/"+created.ID,
		`{"username":"jdoe","email":"jdoe@example.com","groups":["ops"],"disabled":true}`, jsonH, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable user = %d %s", rec.Code, rec.Body.String())
	}
	rec = postJSON(t, handler, "/api/auth/login", `{"username":"jdoe","password":"correct-horse-1"}`, nil)
	if rec.Code != http.StatusForbidden {
		t.Errorf("disabled user login = %d %s, want 403", rec.Code, rec.Body.String())
	}

	// Deleting the group strips the membership.
	rec = doReq(handler, http.MethodDelete, "/api/groups/ops", "", nil, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete group = %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(handler, http.MethodGet, "/api/users", "", nil, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("list users = %d", rec.Code)
	}
	var list struct {
		Users []userJSON `json:"users"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Users) != 1 || len(list.Users[0].Groups) != 0 {
		t.Errorf("users after group delete = %+v, want jdoe with no groups", list.Users)
	}

	// Deleting the user removes their login.
	rec = doReq(handler, http.MethodDelete, "/api/users/"+created.ID, "", nil, admin)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete user = %d %s", rec.Code, rec.Body.String())
	}
	rec = postJSON(t, handler, "/api/auth/login", `{"username":"jdoe","password":"correct-horse-1"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("deleted user login = %d, want 401", rec.Code)
	}
}

func TestUserDomainAssignmentSync(t *testing.T) {
	srv, err := NewServer(config.Config{
		StoreDSN:     filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:      t.TempDir(),
		AuthUsername: "root",
		AuthPassword: "root-password-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	handler := srv.Handler()
	root := loginCookies(t, handler, `{"username":"root","password":"root-password-1"}`)

	if rec := postJSON(t, handler, "/api/groups", `{"name":"prod-team","roles":["viewer"]}`, root); rec.Code != http.StatusCreated {
		t.Fatalf("create group = %d %s", rec.Code, rec.Body.String())
	}
	if rec := postJSON(t, handler, "/api/groups", `{"name":"ops-team","roles":["viewer"]}`, root); rec.Code != http.StatusCreated {
		t.Fatalf("create group ops-team = %d %s", rec.Code, rec.Body.String())
	}
	if rec := postJSON(t, handler, "/api/domains", `{"name":"prod","groups":["prod-team"],"localGroups":["ops-team"]}`, root); rec.Code != http.StatusCreated {
		t.Fatalf("create domain = %d %s", rec.Code, rec.Body.String())
	}

	members := func() []string {
		t.Helper()
		rec := doReq(handler, http.MethodGet, "/api/domains/prod", "", nil, root)
		if rec.Code != http.StatusOK {
			t.Fatalf("get domain = %d %s", rec.Code, rec.Body.String())
		}
		var detail struct {
			Members     []string `json:"members"`
			Groups      []string `json:"groups"`
			LocalGroups []string `json:"localGroups"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
			t.Fatal(err)
		}
		if len(detail.Groups) != 1 || detail.Groups[0] != "prod-team" {
			t.Fatalf("domain groups = %v, want [prod-team]", detail.Groups)
		}
		if len(detail.LocalGroups) != 1 || detail.LocalGroups[0] != "ops-team" {
			t.Fatalf("domain localGroups = %v, want [ops-team]", detail.LocalGroups)
		}
		return detail.Members
	}

	// Create user assigned to the domain.
	rec := postJSON(t, handler, "/api/users", `{"username":"alice","password":"correct-horse-1","groups":["prod-team"],"domains":["prod"]}`, root)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create user = %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("decode created user: %v body=%s", err, rec.Body.String())
	}
	if got := members(); len(got) != 1 || got[0] != created.ID {
		t.Fatalf("domain members after create = %v, want [%s]", got, created.ID)
	}

	// Bob joins via the bound local group only (no explicit assignment).
	brec := postJSON(t, handler, "/api/users", `{"username":"bob","password":"correct-horse-1","groups":["ops-team"]}`, root)
	if brec.Code != http.StatusCreated {
		t.Fatalf("create bob = %d %s", brec.Code, brec.Body.String())
	}
	var bob struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(brec.Body.Bytes(), &bob); err != nil || bob.ID == "" {
		t.Fatalf("decode bob: %v body=%s", err, brec.Body.String())
	}
	if got := members(); len(got) != 2 {
		t.Fatalf("domain members after bob (local group) = %v, want 2 (alice+bob)", got)
	}

	// Clearing domains on update removes the assignment.
	rec = doReq(handler, http.MethodPut, "/api/users/"+created.ID,
		`{"username":"alice","password":"","groups":["prod-team"],"domains":[]}`,
		map[string]string{"Content-Type": "application/json"}, root)
	if rec.Code != http.StatusOK {
		t.Fatalf("update user (clear domains) = %d %s", rec.Code, rec.Body.String())
	}
	if got := members(); len(got) != 1 || got[0] != bob.ID {
		t.Fatalf("domain members after clear = %v, want [bob] (local group only)", got)
	}

	// Reassign, then delete the user: membership is cleaned up.
	rec = doReq(handler, http.MethodPut, "/api/users/"+created.ID,
		`{"username":"alice","password":"","groups":["prod-team"],"domains":["prod"]}`,
		map[string]string{"Content-Type": "application/json"}, root)
	if rec.Code != http.StatusOK {
		t.Fatalf("update user (assign domain) = %d %s", rec.Code, rec.Body.String())
	}
	if got := members(); len(got) != 2 {
		t.Fatalf("domain members after reassign = %v, want 2 (alice+bob)", got)
	}
	if rec := doReq(handler, http.MethodDelete, "/api/users/"+created.ID, "", nil, root); rec.Code != http.StatusOK {
		t.Fatalf("delete user = %d %s", rec.Code, rec.Body.String())
	}
	if got := members(); len(got) != 1 || got[0] != bob.ID {
		t.Fatalf("domain members after delete = %v, want [bob]", got)
	}
}

func TestGroupDirectPermissionsFlow(t *testing.T) {
	handler := newAuthTestServer(t)
	admin := adminCookies(t, handler)

	// Group with direct permissions only (no roles).
	rec := postJSON(t, handler, "/api/groups", `{"name":"readers","permissions":["clusters:read","jobs:cancel"]}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create readers group = %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"permissions":["clusters:read","jobs:cancel"]`) {
		t.Errorf("group response missing permissions: %s", rec.Body.String())
	}
	// Unknown permission rejected.
	rec = postJSON(t, handler, "/api/groups", `{"name":"badperm","permissions":["clusters:fly"]}`, admin)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("bad permission group = %d, want 400", rec.Code)
	}
	// Permission catalog endpoint (users:read).
	rec = doReq(handler, http.MethodGet, "/api/permissions", "", nil, admin)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"clusters:read"`) || !strings.Contains(rec.Body.String(), `"*"`) {
		t.Fatalf("list permissions = %d %s", rec.Code, rec.Body.String())
	}

	rec = postJSON(t, handler, "/api/users",
		`{"username":"dave","password":"correct-horse-1","groups":["readers"]}`, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create dave = %d %s", rec.Code, rec.Body.String())
	}
	dave := loginCookies(t, handler, `{"username":"dave","password":"correct-horse-1"}`)
	rec = doReq(handler, http.MethodGet, "/api/auth/me", "", nil, dave)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"clusters:read"`) ||
		!strings.Contains(rec.Body.String(), `"jobs:cancel"`) || strings.Contains(rec.Body.String(), `"clusters:deploy"`) {
		t.Fatalf("dave /me = %d %s", rec.Code, rec.Body.String())
	}
	// Dave lacks users:read, so no permission catalog and no group admin.
	rec = doReq(handler, http.MethodGet, "/api/permissions", "", nil, dave)
	if rec.Code != http.StatusForbidden {
		t.Errorf("dave list permissions = %d, want 403", rec.Code)
	}
}

// TestManagedDirectoryCustomRoleWithUsersPermission proves directory
// administration is permission-based, not admin-role-based: a custom
// role holding only users:read/users:write (+ clusters:read) can manage
// users and groups.
func TestManagedDirectoryCustomRoleWithUsersPermission(t *testing.T) {
	srv, err := NewServer(config.Config{
		StoreDSN:     filepath.Join(t.TempDir(), "clusters.json"),
		DataDir:      t.TempDir(),
		AuthUsername: "root",
		AuthPassword: "root-password-1",
		RolesJSON:    `{"diradmin":["users:read","users:write","clusters:read"]}`,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	handler := srv.Handler()

	root := loginCookies(t, handler, `{"username":"root","password":"root-password-1"}`)
	rec := postJSON(t, handler, "/api/groups", `{"name":"diradmins","roles":["diradmin"]}`, root)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create diradmins group = %d %s", rec.Code, rec.Body.String())
	}
	rec = postJSON(t, handler, "/api/users",
		`{"username":"boss","password":"boss-password-1","groups":["diradmins"]}`, root)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create boss user = %d %s", rec.Code, rec.Body.String())
	}

	boss := loginCookies(t, handler, `{"username":"boss","password":"boss-password-1"}`)
	rec = doReq(handler, http.MethodGet, "/api/auth/me", "", nil, boss)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"diradmin"`) {
		t.Fatalf("boss /me = %d %s", rec.Code, rec.Body.String())
	}
	// diradmin (no admin role) can read+write the directory…
	rec = doReq(handler, http.MethodGet, "/api/users", "", nil, boss)
	if rec.Code != http.StatusOK {
		t.Fatalf("diradmin list users = %d %s", rec.Code, rec.Body.String())
	}
	rec = postJSON(t, handler, "/api/groups", `{"name":"temp-group","roles":["viewer"]}`, boss)
	if rec.Code != http.StatusCreated {
		t.Fatalf("diradmin create group = %d %s", rec.Code, rec.Body.String())
	}
	rec = doReq(handler, http.MethodDelete, "/api/groups/temp-group", "", nil, boss)
	if rec.Code != http.StatusOK {
		t.Fatalf("diradmin delete group = %d %s", rec.Code, rec.Body.String())
	}
	// …but cannot touch server settings (no settings:write).
	rec = doReq(handler, http.MethodGet, "/api/settings", "", nil, boss)
	if rec.Code != http.StatusForbidden {
		t.Errorf("diradmin get settings = %d, want 403", rec.Code)
	}
}
