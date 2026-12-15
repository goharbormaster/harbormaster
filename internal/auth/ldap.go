package auth

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	ldapv3 "github.com/go-ldap/ldap/v3"

	"github.com/goharbormaster/harbormaster/internal/config"
)

// LDAP login: locate the user entry by a search filter over the login
// identifier (username or email), collect groups (user-entry group
// attribute and/or a group-object search), then verify the password with
// a user bind. The resulting groups map to roles exactly like OIDC groups.
//
// Two error classes matter to callers: ErrLDAPInvalidCredentials (user
// unknown/ambiguous or bind rejected — answer 401) and
// ErrLDAPUnavailable (no server reachable / service bind broken —
// answer 503 so operators can tell misconfiguration from a bad password).

var (
	ErrLDAPInvalidCredentials = errors.New("invalid credentials")
	ErrLDAPUnavailable        = errors.New("LDAP server unavailable")
)

const defaultLDAPTimeout = 10 * time.Second

// ldapConn is the subset of *ldapv3.Conn the authenticator uses (an
// interface so tests can inject a fake without a real directory).
type ldapConn interface {
	Bind(username, password string) error
	Search(*ldapv3.SearchRequest) (*ldapv3.SearchResult, error)
	StartTLS(*tls.Config) error
	SetTimeout(time.Duration)
	Close() error
}

type ldapDialFunc func(url string, tlsConfig *tls.Config, timeout time.Duration) (ldapConn, error)

func dialLDAP(url string, tlsConfig *tls.Config, timeout time.Duration) (ldapConn, error) {
	return ldapv3.DialURL(url,
		ldapv3.DialWithTLSConfig(tlsConfig),
		ldapv3.DialWithDialer(&net.Dialer{Timeout: timeout}),
	)
}

// LDAPUser is a verified directory entry.
type LDAPUser struct {
	DN          string
	Username    string
	Email       string
	DisplayName string
	FirstName   string
	LastName    string
	Title       string
	Groups      []string
}

// LDAPAuthenticator verifies credentials against one directory config.
type LDAPAuthenticator struct {
	urls               []string
	bindDN             string
	bindPassword       string
	baseDN             string
	userFilter         string
	usernameAttr       string
	emailAttr          string
	groupAttr          string
	groupBaseDN        string
	groupFilter        string
	groupNameAttr      string
	useStartTLS        bool
	insecureSkipVerify bool
	timeout            time.Duration
	dial               ldapDialFunc
}

// NewLDAPAuthenticator builds an authenticator from config, applying the
// same defaults as config.Normalize (directly-constructed configs in
// tests may not have been normalized). Returns nil when LDAP is not
// configured (no URL or no base DN).
func NewLDAPAuthenticator(cfg config.Config) *LDAPAuthenticator {
	urls := cfg.LDAPURLs()
	if len(urls) == 0 || strings.TrimSpace(cfg.LDAPBaseDN) == "" {
		return nil
	}
	a := &LDAPAuthenticator{
		urls:               urls,
		bindDN:             strings.TrimSpace(cfg.LDAPBindDN),
		bindPassword:       cfg.LDAPBindPassword,
		baseDN:             strings.TrimSpace(cfg.LDAPBaseDN),
		userFilter:         strings.TrimSpace(cfg.LDAPUserFilter),
		usernameAttr:       strings.TrimSpace(cfg.LDAPUsernameAttr),
		emailAttr:          strings.TrimSpace(cfg.LDAPEmailAttr),
		groupAttr:          strings.TrimSpace(cfg.LDAPGroupAttr),
		groupBaseDN:        strings.TrimSpace(cfg.LDAPGroupBaseDN),
		groupFilter:        strings.TrimSpace(cfg.LDAPGroupFilter),
		groupNameAttr:      strings.TrimSpace(cfg.LDAPGroupNameAttr),
		useStartTLS:        cfg.LDAPUseStartTLS,
		insecureSkipVerify: cfg.LDAPInsecureSkipVerify,
		timeout:            defaultLDAPTimeout,
		dial:               dialLDAP,
	}
	if a.userFilter == "" {
		a.userFilter = "(|(uid=%s)(mail=%s)(sAMAccountName=%s))"
	}
	if a.usernameAttr == "" {
		a.usernameAttr = "uid"
	}
	if a.emailAttr == "" {
		a.emailAttr = "mail"
	}
	if a.groupAttr == "" {
		a.groupAttr = "memberOf"
	}
	if a.groupNameAttr == "" {
		a.groupNameAttr = "cn"
	}
	if a.groupBaseDN != "" && a.groupFilter == "" {
		a.groupFilter = "(member=%s)"
	}
	return a
}

func (a *LDAPAuthenticator) tlsConfig() *tls.Config {
	return &tls.Config{
		InsecureSkipVerify: a.insecureSkipVerify, //nolint:gosec // operator opt-in for lab/self-signed directories
		MinVersion:         tls.VersionTLS12,
	}
}

func (a *LDAPAuthenticator) timeLimitSeconds() int {
	secs := int(a.timeout.Seconds())
	if secs < 1 {
		secs = 1
	}
	return secs
}

// dialAndBind connects to one URL, upgrades with StartTLS when
// configured, and binds the service account when one is configured
// (anonymous otherwise). The caller owns Close.
func (a *LDAPAuthenticator) dialAndBind(rawURL string) (ldapConn, error) {
	tlsCfg := a.tlsConfig()
	conn, err := a.dial(rawURL, tlsCfg, a.timeout)
	if err != nil {
		return nil, err
	}
	conn.SetTimeout(a.timeout)
	if strings.HasPrefix(strings.ToLower(rawURL), "ldap://") && a.useStartTLS {
		if err := conn.StartTLS(tlsCfg); err != nil {
			conn.Close()
			return nil, fmt.Errorf("starttls: %w", err)
		}
	}
	if a.bindDN != "" {
		if err := conn.Bind(a.bindDN, a.bindPassword); err != nil {
			conn.Close()
			return nil, fmt.Errorf("service bind as %q: %w", a.bindDN, err)
		}
	}
	return conn, nil
}

// Ping checks reachability (dial + optional StartTLS + service bind)
// against the first server that answers. Used to validate LDAP settings
// before persisting them, mirroring OIDC discovery validation.
func (a *LDAPAuthenticator) Ping(ctx context.Context) error {
	if a == nil {
		return fmt.Errorf("LDAP is not configured")
	}
	var lastErr error
	for _, rawURL := range a.urls {
		if err := ctx.Err(); err != nil {
			return err
		}
		conn, err := a.dialAndBind(rawURL)
		if err != nil {
			lastErr = err
			continue
		}
		conn.Close()
		return nil
	}
	return fmt.Errorf("%w: %v", ErrLDAPUnavailable, lastErr)
}

// Authenticate verifies identifier+password and returns the directory
// user with groups. See the package-level error contract above.
func (a *LDAPAuthenticator) Authenticate(ctx context.Context, identifier, password string) (*LDAPUser, error) {
	if a == nil {
		return nil, ErrLDAPInvalidCredentials
	}
	identifier = strings.TrimSpace(identifier)
	// An empty password must never reach Bind: some directories treat an
	// empty-password bind as anonymous and would "succeed".
	if identifier == "" || password == "" {
		return nil, ErrLDAPInvalidCredentials
	}

	var lastErr error
	for _, rawURL := range a.urls {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		user, err := a.authenticateOn(rawURL, identifier, password)
		if err == nil {
			return user, nil
		}
		if errors.Is(err, ErrLDAPInvalidCredentials) {
			return nil, err
		}
		lastErr = err
		slog.Debug("LDAP authentication attempt failed; trying next server", "url", rawURL, "error", err)
	}
	return nil, fmt.Errorf("%w: %v", ErrLDAPUnavailable, lastErr)
}

func (a *LDAPAuthenticator) authenticateOn(rawURL, identifier, password string) (*LDAPUser, error) {
	conn, err := a.dialAndBind(rawURL)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	attrs := uniqueStrings(a.usernameAttr, a.emailAttr, a.groupAttr,
		"displayName", "givenName", "sn", "title")
	userReq := ldapv3.NewSearchRequest(
		a.baseDN, ldapv3.ScopeWholeSubtree, ldapv3.NeverDerefAliases,
		2, a.timeLimitSeconds(), false,
		renderLDAPFilter(a.userFilter, identifier), attrs, nil,
	)
	result, err := conn.Search(userReq)
	if err != nil {
		return nil, fmt.Errorf("user search: %w", err)
	}
	if len(result.Entries) == 0 {
		return nil, ErrLDAPInvalidCredentials
	}
	if len(result.Entries) > 1 {
		slog.Warn("LDAP login ambiguous: multiple entries match the identifier", "identifier", identifier)
		return nil, ErrLDAPInvalidCredentials
	}
	entry := result.Entries[0]

	user := &LDAPUser{
		DN:          entry.DN,
		Username:    firstEntryValue(entry, identifier, a.usernameAttr, "uid", "sAMAccountName", "cn", "mail"),
		Email:       firstEntryValue(entry, "", a.emailAttr, "mail", "userPrincipalName"),
		DisplayName: firstEntryValue(entry, "", "displayName", "cn"),
		FirstName:   firstEntryValue(entry, "", "givenName"),
		LastName:    firstEntryValue(entry, "", "sn", "surname"),
		Title:       firstEntryValue(entry, "", "title"),
		Groups:      ldapGroupNames(entry.GetEqualFoldAttributeValues(a.groupAttr)),
	}

	if a.groupBaseDN != "" && a.groupFilter != "" {
		user.Groups = a.appendSearchedGroups(conn, user)
	}

	if err := conn.Bind(entry.DN, password); err != nil {
		return nil, ErrLDAPInvalidCredentials
	}
	return user, nil
}

func (a *LDAPAuthenticator) appendSearchedGroups(conn ldapConn, user *LDAPUser) []string {
	req := ldapv3.NewSearchRequest(
		a.groupBaseDN, ldapv3.ScopeWholeSubtree, ldapv3.NeverDerefAliases,
		0, a.timeLimitSeconds(), false,
		renderLDAPFilter(a.groupFilter, user.DN), []string{a.groupNameAttr}, nil,
	)
	result, err := conn.Search(req)
	if err != nil {
		slog.Warn("LDAP group search failed; continuing with user-entry groups", "error", err)
		return user.Groups
	}
	groups := user.Groups
	for _, entry := range result.Entries {
		groups = append(groups, ldapGroupNames([]string{entry.GetEqualFoldAttributeValue(a.groupNameAttr), entry.DN})...)
	}
	return dedupeStrings(groups)
}

// renderLDAPFilter substitutes every %s placeholder with the
// filter-escaped value (identifier or DN, per template).
func renderLDAPFilter(template, value string) string {
	return strings.ReplaceAll(template, "%s", ldapv3.EscapeFilter(value))
}

func firstEntryValue(entry *ldapv3.Entry, fallback string, attrs ...string) string {
	for _, attr := range attrs {
		if attr == "" {
			continue
		}
		if v := strings.TrimSpace(entry.GetEqualFoldAttributeValue(attr)); v != "" {
			return v
		}
	}
	return fallback
}

// ldapGroupNames expands group attribute values: each value is kept
// verbatim (full DN or plain name) and, for DNs, the first RDN value
// (the CN) is added too — operator group lists (hm-admins) and full-DN
// mappings both resolve.
func ldapGroupNames(values []string) []string {
	var out []string
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		out = append(out, v)
		if cn := firstRDNValue(v); cn != "" && cn != v {
			out = append(out, cn)
		}
	}
	return dedupeStrings(out)
}

func firstRDNValue(dn string) string {
	first := dn
	if idx := strings.Index(first, ","); idx >= 0 {
		first = first[:idx]
	}
	eq := strings.Index(first, "=")
	if eq < 0 || eq == len(first)-1 {
		return ""
	}
	return strings.TrimSpace(first[eq+1:])
}

func uniqueStrings(values ...string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func dedupeStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}
