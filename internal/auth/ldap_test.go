package auth

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/goharbormaster/harbormaster/internal/config"
)

// fakeLDAPConn is an in-memory ldapConn double. Bind succeeds only for
// DNs present in passwords with the matching password; Search delegates
// to searchFn (receives every request, so tests can assert filters).
type fakeLDAPConn struct {
	passwords map[string]string
	searchFn  func(*ldapv3.SearchRequest) (*ldapv3.SearchResult, error)
	binds     []string
	filters   []string
	closed    bool
}

func (f *fakeLDAPConn) Bind(username, password string) error {
	f.binds = append(f.binds, username)
	if want, ok := f.passwords[username]; ok && want == password {
		return nil
	}
	return fmt.Errorf("invalid credentials (49)")
}

func (f *fakeLDAPConn) Search(req *ldapv3.SearchRequest) (*ldapv3.SearchResult, error) {
	f.filters = append(f.filters, req.Filter)
	if f.searchFn != nil {
		return f.searchFn(req)
	}
	return &ldapv3.SearchResult{}, nil
}

func (f *fakeLDAPConn) StartTLS(*tls.Config) error { return nil }
func (f *fakeLDAPConn) SetTimeout(time.Duration)   {}
func (f *fakeLDAPConn) Close() error               { f.closed = true; return nil }

func ldapEntry(dn string, attrs map[string][]string) *ldapv3.Entry {
	e := &ldapv3.Entry{DN: dn}
	for name, values := range attrs {
		// go-ldap normalizes attribute names to lowercase on the wire;
		// mirror that here.
		e.Attributes = append(e.Attributes, &ldapv3.EntryAttribute{
			Name:   strings.ToLower(name),
			Values: values,
		})
	}
	return e
}

func testLDAPAuthenticator(t *testing.T, conn *fakeLDAPConn, mutate func(*config.Config)) *LDAPAuthenticator {
	t.Helper()
	cfg := config.Config{
		LDAPURL:    "ldap://127.0.0.1:389",
		LDAPBaseDN: "dc=example,dc=com",
	}
	if mutate != nil {
		mutate(&cfg)
	}
	a := NewLDAPAuthenticator(cfg)
	if a == nil {
		t.Fatal("authenticator should be configured")
	}
	a.dial = func(string, *tls.Config, time.Duration) (ldapConn, error) {
		return conn, nil
	}
	return a
}

const testUserDN = "uid=jdoe,ou=people,dc=example,dc=com"

func TestLDAPAuthenticateByEmail(t *testing.T) {
	conn := &fakeLDAPConn{
		passwords: map[string]string{testUserDN: "s3cret"},
		searchFn: func(req *ldapv3.SearchRequest) (*ldapv3.SearchResult, error) {
			if strings.Contains(req.Filter, "ou=groups") || req.BaseDN == "ou=groups,dc=example,dc=com" {
				return &ldapv3.SearchResult{Entries: []*ldapv3.Entry{
					ldapEntry("cn=hm-admins,ou=groups,dc=example,dc=com", map[string][]string{"cn": {"hm-admins"}}),
				}}, nil
			}
			return &ldapv3.SearchResult{Entries: []*ldapv3.Entry{
				ldapEntry(testUserDN, map[string][]string{
					"uid":      {"jdoe"},
					"mail":     {"jdoe@example.com"},
					"memberOf": {"CN=hm-ops,OU=Groups,DC=example,DC=com"},
				}),
			}}, nil
		},
	}
	a := testLDAPAuthenticator(t, conn, func(cfg *config.Config) {
		cfg.LDAPGroupBaseDN = "ou=groups,dc=example,dc=com"
		cfg.LDAPGroupFilter = "(member=%s)"
	})

	user, err := a.Authenticate(context.Background(), "jdoe@example.com", "s3cret")
	if err != nil {
		t.Fatalf("authenticate by email: %v", err)
	}
	if user.DN != testUserDN || user.Username != "jdoe" || user.Email != "jdoe@example.com" {
		t.Errorf("user = %+v", user)
	}
	for _, want := range []string{"hm-ops", "CN=hm-ops,OU=Groups,DC=example,DC=com", "hm-admins"} {
		found := false
		for _, g := range user.Groups {
			if g == want {
				found = true
			}
		}
		if !found {
			t.Errorf("groups %v missing %q", user.Groups, want)
		}
	}
	// The user filter must have looked the identifier up by email too,
	// and the final bind must be the user bind with the given password.
	if len(conn.filters) == 0 || !strings.Contains(conn.filters[0], "(mail=jdoe@example.com)") {
		t.Errorf("user search filter = %v", conn.filters)
	}
	if len(conn.binds) != 1 || conn.binds[0] != testUserDN {
		t.Errorf("binds = %v, want single user bind", conn.binds)
	}
	if !conn.closed {
		t.Error("connection must be closed after authentication")
	}
}

func TestLDAPAuthenticateRejectsWrongPasswordAndUnknownUser(t *testing.T) {
	conn := &fakeLDAPConn{
		passwords: map[string]string{testUserDN: "right"},
		searchFn: func(*ldapv3.SearchRequest) (*ldapv3.SearchResult, error) {
			return &ldapv3.SearchResult{Entries: []*ldapv3.Entry{
				ldapEntry(testUserDN, map[string][]string{"uid": {"jdoe"}}),
			}}, nil
		},
	}
	a := testLDAPAuthenticator(t, conn, nil)
	if _, err := a.Authenticate(context.Background(), "jdoe", "wrong"); !errors.Is(err, ErrLDAPInvalidCredentials) {
		t.Errorf("wrong password err = %v, want ErrLDAPInvalidCredentials", err)
	}

	notFound := &fakeLDAPConn{passwords: map[string]string{}}
	a = testLDAPAuthenticator(t, notFound, nil)
	if _, err := a.Authenticate(context.Background(), "ghost", "right"); !errors.Is(err, ErrLDAPInvalidCredentials) {
		t.Errorf("unknown user err = %v, want ErrLDAPInvalidCredentials", err)
	}
	if len(notFound.binds) != 0 {
		t.Errorf("unknown user must not reach user bind, binds = %v", notFound.binds)
	}
}

func TestLDAPEmptyPasswordNeverBinds(t *testing.T) {
	dialed := false
	conn := &fakeLDAPConn{passwords: map[string]string{testUserDN: ""}}
	a := testLDAPAuthenticator(t, conn, nil)
	a.dial = func(string, *tls.Config, time.Duration) (ldapConn, error) {
		dialed = true
		return conn, nil
	}
	if _, err := a.Authenticate(context.Background(), "jdoe", ""); !errors.Is(err, ErrLDAPInvalidCredentials) {
		t.Errorf("empty password err = %v, want invalid credentials", err)
	}
	if dialed {
		t.Error("empty password must be rejected before dialing (anonymous-bind guard)")
	}
}

func TestLDAPUnavailableWhenServerUnreachableOrServiceBindFails(t *testing.T) {
	a := testLDAPAuthenticator(t, nil, nil)
	a.dial = func(string, *tls.Config, time.Duration) (ldapConn, error) {
		return nil, fmt.Errorf("dial tcp 127.0.0.1:389: connect refused")
	}
	if _, err := a.Authenticate(context.Background(), "jdoe", "pw"); !errors.Is(err, ErrLDAPUnavailable) {
		t.Errorf("unreachable err = %v, want ErrLDAPUnavailable", err)
	}
	if err := a.Ping(context.Background()); !errors.Is(err, ErrLDAPUnavailable) {
		t.Errorf("ping err = %v, want ErrLDAPUnavailable", err)
	}

	// Service-account bind failure is a configuration/infra problem (503),
	// not a user credential failure (401).
	conn := &fakeLDAPConn{passwords: map[string]string{testUserDN: "pw"}}
	a = testLDAPAuthenticator(t, conn, func(cfg *config.Config) {
		cfg.LDAPBindDN = "cn=readonly,dc=example,dc=com"
		cfg.LDAPBindPassword = "wrong-service-pw"
	})
	if _, err := a.Authenticate(context.Background(), "jdoe", "pw"); !errors.Is(err, ErrLDAPUnavailable) {
		t.Errorf("service bind failure err = %v, want ErrLDAPUnavailable", err)
	}
}

func TestLDAPFilterEscaping(t *testing.T) {
	got := renderLDAPFilter("(|(uid=%s)(mail=%s))", `a*)(|(uid=b`)
	want := `(|(uid=a\2a\29\28|\28uid=b)(mail=a\2a\29\28|\28uid=b))`
	if got != want {
		t.Errorf("escaped filter = %q, want %q", got, want)
	}
}

func TestLDAPGroupNamesFromDNs(t *testing.T) {
	got := ldapGroupNames([]string{
		"CN=hm-admins,OU=Groups,DC=example,DC=com",
		"cn=hm-admins,ou=groups,dc=example,dc=com", // distinct string, same CN -> de-dup keeps both DNs + one CN
		"plain-name",
		"",
		"  spaced  ",
	})
	wantContains := []string{"CN=hm-admins,OU=Groups,DC=example,DC=com", "hm-admins", "plain-name", "spaced"}
	for _, want := range wantContains {
		found := false
		for _, g := range got {
			if g == want {
				found = true
			}
		}
		if !found {
			t.Errorf("groups %v missing %q", got, want)
		}
	}
	if firstRDNValue("uid=jdoe,ou=people,dc=x") != "jdoe" {
		t.Errorf("firstRDNValue = %q", firstRDNValue("uid=jdoe,ou=people,dc=x"))
	}
	if firstRDNValue("no-equals-here") != "" {
		t.Errorf("non-DN should yield empty CN, got %q", firstRDNValue("no-equals-here"))
	}
}

func TestNewLDAPIdentityRoles(t *testing.T) {
	svc, err := New(config.Config{
		DataDir: t.TempDir(),
		GroupMappings: []config.GroupMapping{
			{External: "hm-admins", Local: "hm-admins"},
			{External: "hm-viewers", Local: "hm-viewers"},
		},
		LDAPURL:    "ldap://127.0.0.1:389",
		LDAPBaseDN: "dc=example,dc=com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !svc.LDAPEnabled() {
		t.Fatal("service should report LDAP enabled")
	}
	for name, role := range map[string]string{"hm-admins": "admin", "hm-viewers": "viewer"} {
		if _, err := svc.CreateGroup(context.Background(), GroupInput{Name: name, Roles: []string{role}}); err != nil {
			t.Fatal(err)
		}
	}
	id := svc.NewLDAPIdentity(context.Background(), testUserDN, "jdoe", "jdoe@example.com", []string{"hm-admins", "hm-viewers"}, "John Doe", "John", "Doe", "Engineer")
	if id.Provider != "ldap" || id.Subject != "ldap:"+testUserDN {
		t.Errorf("identity = %+v", id)
	}
	if id.DisplayName != "John Doe" || id.FirstName != "John" || id.LastName != "Doe" || id.Title != "Engineer" {
		t.Errorf("profile fields not carried: %+v", id)
	}
	if !id.HasPermission(PermSettingsWrite) || !id.HasPermission(PermClustersRead) {
		t.Errorf("admin+viewer identity permissions = %v", id.Permissions)
	}
	unmapped := svc.NewLDAPIdentity(context.Background(), testUserDN, "jdoe", "", []string{"randoms"}, "", "", "", "")
	if len(unmapped.Roles) != 0 {
		t.Errorf("unmapped groups should yield no roles (no default configured), got %v", unmapped.Roles)
	}
}
