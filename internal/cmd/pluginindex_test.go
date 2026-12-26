package cmd

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// signedIndexServer serves body as plugins.json and its Ed25519
// signature as plugins.json.sig, pointing the CLI at the server and
// the generated public key. mutate lets a test tamper with the
// signature response (nil = serve a valid signature).
func signedIndexServer(t *testing.T, body string, mutate func(sig string) (string, bool)) *httptest.Server {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte(body)))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, ".sig") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
			return
		}
		if mutate != nil {
			if s, ok := mutate(sig); !ok {
				http.NotFound(w, r)
				return
			} else {
				sig = s
			}
		}
		_, _ = w.Write([]byte(sig))
	}))
	t.Cleanup(srv.Close)
	oldURL := defaultPluginIndexURL
	defaultPluginIndexURL = srv.URL + "/plugins.json"
	t.Setenv("HARBORMASTER_PLUGIN_INDEX_PUBKEY", hex.EncodeToString(pub))
	t.Cleanup(func() { defaultPluginIndexURL = oldURL })
	return srv
}

func TestResolvePluginSpecViaIndex(t *testing.T) {
	body := `{
			"version": 1,
			"plugins": [
				{"name": "vmware-workstation", "kind": "drydock", "repo": "goharbormaster/drydock-vmware-workstation", "latest": "v1.2.3"},
				{"name": "telegram", "kind": "barrelman", "repo": "goharbormaster/barrelman-telegram", "latest": "v1.0.1"},
				{"name": "mock", "kind": "drydock", "repo": "goharbormaster/drydock-mock"}
			]
		}`
	srv := signedIndexServer(t, body, nil)
	// Count index fetches (two per lookup: body + signature).
	var hits int
	inner := srv.Config.Handler
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		inner.ServeHTTP(w, r)
	})
	ctx := context.Background()
	hc := srv.Client()

	// Bare drydock name resolves to repo + index latest version.
	got, entry, err := resolvePluginSpec(ctx, hc, "vmware-workstation", "drydock")
	if err != nil {
		t.Fatal(err)
	}
	if got != "goharbormaster/drydock-vmware-workstation@v1.2.3" || entry != "vmware-workstation" {
		t.Errorf("resolved = %q entry=%q", got, entry)
	}

	// Explicit @version wins over the index latest.
	got, _, err = resolvePluginSpec(ctx, hc, "telegram@v9.9.9", "barrelman")
	if err != nil {
		t.Fatal(err)
	}
	if got != "goharbormaster/barrelman-telegram@v9.9.9" {
		t.Errorf("resolved = %q", got)
	}

	// No latest in index: bare repo slug, latest-release lookup downstream.
	got, _, err = resolvePluginSpec(ctx, hc, "mock", "drydock")
	if err != nil {
		t.Fatal(err)
	}
	if got != "goharbormaster/drydock-mock" {
		t.Errorf("resolved = %q", got)
	}

	// Kind filtering: telegram is not a drydock.
	if _, _, err := resolvePluginSpec(ctx, hc, "telegram", "drydock"); err == nil || !strings.Contains(err.Error(), "unknown drydock plugin") {
		t.Errorf("kind mismatch err = %v", err)
	}

	// Slug and URL forms pass through without hitting the index.
	before := hits
	got, entry, err = resolvePluginSpec(ctx, hc, "someone/some-repo@v1", "drydock")
	if err != nil || got != "someone/some-repo@v1" || entry != "" {
		t.Errorf("passthrough = %q/%q err=%v", got, entry, err)
	}
	if hits != before {
		t.Error("index must not be fetched for slug specs")
	}
}

func TestFetchPluginIndexSignature(t *testing.T) {
	body := `{"version":1,"plugins":[{"name":"mock","kind":"drydock","repo":"goharbormaster/drydock-mock","latest":"v1.0.1"}]}`
	ctx := context.Background()

	// Valid signature: the index is returned.
	srv := signedIndexServer(t, body, nil)
	if _, err := fetchPluginIndex(ctx, srv.Client()); err != nil {
		t.Fatalf("signed index rejected: %v", err)
	}

	// Missing signature file: refused.
	srv = signedIndexServer(t, body, func(string) (string, bool) { return "", false })
	if _, err := fetchPluginIndex(ctx, srv.Client()); err == nil || !strings.Contains(err.Error(), "not verifiable") {
		t.Errorf("missing signature err = %v", err)
	}

	// Tampered signature (a tampered index body fails the same check): refused.
	srv = signedIndexServer(t, body, func(s string) (string, bool) {
		raw, _ := base64.StdEncoding.DecodeString(s)
		raw[0] ^= 1
		return base64.StdEncoding.EncodeToString(raw), true
	})
	if _, err := fetchPluginIndex(ctx, srv.Client()); err == nil || !strings.Contains(err.Error(), "verification failed") {
		t.Errorf("tampered signature err = %v", err)
	}

	// Signed by another key than the compiled-in one: refused.
	srv = signedIndexServer(t, body, nil)
	t.Setenv("HARBORMASTER_PLUGIN_INDEX_PUBKEY", strings.Repeat("00", ed25519.PublicKeySize))
	if _, err := fetchPluginIndex(ctx, srv.Client()); err == nil || !strings.Contains(err.Error(), "verification failed") {
		t.Errorf("wrong key err = %v", err)
	}

	// Malformed override key: refused before any fetch.
	t.Setenv("HARBORMASTER_PLUGIN_INDEX_PUBKEY", "zz")
	if _, err := fetchPluginIndex(ctx, srv.Client()); err == nil || !strings.Contains(err.Error(), "public key") {
		t.Errorf("bad key err = %v", err)
	}
}
