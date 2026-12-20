package backend

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
)

// The OIDC state/PKCE cookies are host-scoped: starting the flow on a host
// that differs from the configured redirect URL makes the first callback
// fail (state mismatch) and only a retry on the callback host succeed. The
// login handler must move the browser to the callback host first.
func TestOIDCLoginRedirectsToCallbackHost(t *testing.T) {
	s := &Server{cfg: config.Config{OIDCRedirectURL: "https://localhost:8443/auth/callback"}}
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8443/auth/login?next=%2Fcluster", nil)
	rec := httptest.NewRecorder()

	s.handleOIDCLogin(rec, req)

	if rec.Code != http.StatusFound {
		t.Fatalf("status = %d, want 302", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "https://localhost:8443/auth/login?next=%2Fcluster" {
		t.Errorf("Location = %q", got)
	}
	if cookies := rec.Result().Cookies(); len(cookies) != 0 {
		t.Errorf("no flow cookies may be set before the host is canonical, got %d", len(cookies))
	}
}

func TestOIDCLoginSameHostKeepsFlow(t *testing.T) {
	s := &Server{cfg: config.Config{OIDCRedirectURL: "http://localhost:8080/auth/callback"}}
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8080/auth/login", nil)
	rec := httptest.NewRecorder()

	s.handleOIDCLogin(rec, req)

	// No provider configured in the test: the handler bails to the login
	// page instead of bouncing hosts.
	if got := rec.Header().Get("Location"); got != "/login?error=oidc_not_configured" {
		t.Errorf("Location = %q", got)
	}
}
