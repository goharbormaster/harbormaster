package backend

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestSplitConsoleCommand(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []string
	}{
		{"simple", "harbormaster cluster list", []string{"harbormaster", "cluster", "list"}},
		{"extra spaces", "  harbormaster   status  ", []string{"harbormaster", "status"}},
		{"double quotes", `harbormaster drydock info "my plugin"`, []string{"harbormaster", "drydock", "info", "my plugin"}},
		{"single quotes", `harbormaster cluster create -f 'my cluster.yaml'`, []string{"harbormaster", "cluster", "create", "-f", "my cluster.yaml"}},
		{"escaped space", `harbormaster cluster kubeconfig --name my\ cluster`, []string{"harbormaster", "cluster", "kubeconfig", "--name", "my cluster"}},
		{"equals value", "harbormaster cluster create --conn baseURL=http://127.0.0.1:8697", []string{"harbormaster", "cluster", "create", "--conn", "baseURL=http://127.0.0.1:8697"}},
		{"empty quoted arg", `harbormaster cluster create --conn x=""`, []string{"harbormaster", "cluster", "create", "--conn", "x="}},
		{"empty input", "   ", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := splitConsoleCommand(tt.in)
			if err != nil {
				t.Fatalf("splitConsoleCommand(%q): %v", tt.in, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("splitConsoleCommand(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
	if _, err := splitConsoleCommand(`harbormaster cluster create -f "unterminated`); err == nil {
		t.Error("unterminated quote: want error, got nil")
	}
}

func TestConsoleRequiredPermission(t *testing.T) {
	cases := map[string]string{
		"cluster list":       "clusters:read",
		"cluster create":     "clusters:deploy",
		"cluster delete":     "clusters:delete",
		"cluster kubeconfig": "clusters:kubeconfig",
		"drydock list":       "drydocks:read",
		"drydock fields":     "drydocks:read",
		"drydock install":    "drydocks:manage",
		"drydock delete":     "drydocks:manage",
		"status":             "clusters:read",
	}
	for phrase, want := range cases {
		perm, gotPhrase, ok := consoleRequiredPermission(strings.Fields(phrase))
		if !ok || string(perm) != want || gotPhrase != phrase {
			t.Errorf("consoleRequiredPermission(%q) = %q,%q,%v want %q,%q,true", phrase, perm, gotPhrase, ok, want, phrase)
		}
	}
	if _, _, ok := consoleRequiredPermission([]string{"version"}); ok {
		t.Error("version: want no permission requirement")
	}
	if _, _, ok := consoleRequiredPermission([]string{"cluster", "frobnicate"}); ok {
		t.Error("unknown action: want no pre-check (CLI child errors)")
	}
}

// Permission pre-checks run before any spawn, so they are safe to
// test under `go test`: a viewer-token identity (clusters:read only,
// via the test server's HARBORMASTER_TOKEN group) must be refused for
// destructive subcommands with 403 naming the required permission.
func TestConsoleExecPermissionRejected(t *testing.T) {
	_, handler, _ := newSettingsServer(t)
	h := map[string]string{"Content-Type": "application/json", "Authorization": "Bearer viewer-token"}

	cases := []struct {
		body string
		perm string
	}{
		{`{"command":"harbormaster cluster delete --name demo"}`, "clusters:delete"},
		{`{"command":"harbormaster cluster kubeconfig --name demo"}`, "clusters:kubeconfig"},
		{`{"command":"harbormaster drydock install someone/someplugin"}`, "drydocks:manage"},
	}
	for _, tt := range cases {
		rec := doReq(handler, http.MethodPost, "/api/console/exec", tt.body, h, nil)
		if rec.Code != http.StatusForbidden {
			t.Errorf("POST %s = %d, want 403 (%s)", tt.body, rec.Code, rec.Body.String())
			continue
		}
		if !strings.Contains(rec.Body.String(), tt.perm) {
			t.Errorf("POST %s body %q missing permission %q", tt.body, rec.Body.String(), tt.perm)
		}
	}
}

// Rejection paths only: the success path spawns the real binary (under
// `go test` os.Executable is the test binary), so it is covered by
// manual/live smoke instead.
func TestConsoleExecRejections(t *testing.T) {
	_, handler, _ := newSettingsServer(t)
	cookies := adminCookies(t, handler)
	h := map[string]string{"Content-Type": "application/json"}

	cases := []struct {
		name string
		body string
		auth bool
		want int
	}{
		{"unauthenticated", `{"command":"harbormaster version"}`, false, http.StatusUnauthorized},
		{"empty", `{"command":"  "}`, true, http.StatusBadRequest},
		{"not harbormaster", `{"command":"rm -rf /"}`, true, http.StatusBadRequest},
		{"serve blocked", `{"command":"harbormaster serve --addr :9999"}`, true, http.StatusBadRequest},
		{"credential blocked", `{"command":"harbormaster credential get-token --issuer https://example.com"}`, true, http.StatusBadRequest},
		{"unknown subcommand", `{"command":"harbormaster frobnicate"}`, true, http.StatusBadRequest},
		{"unterminated quote", `{"command":"harbormaster cluster create -f \"x"}`, true, http.StatusBadRequest},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			var ck []*http.Cookie
			if tt.auth {
				ck = cookies
			}
			rec := doReq(handler, http.MethodPost, "/api/console/exec", tt.body, h, ck)
			if rec.Code != tt.want {
				t.Errorf("POST %s = %d, want %d (%s)", tt.body, rec.Code, tt.want, rec.Body.String())
			}
		})
	}
}
