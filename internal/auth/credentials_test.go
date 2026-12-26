package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestCredentialStoreRefreshRotatesAndCaches(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if got := r.Form.Get("grant_type"); got != "refresh_token" {
			t.Errorf("grant_type = %q, want refresh_token", got)
		}
		if got := r.Form.Get("refresh_token"); got != "rt-old" {
			t.Errorf("refresh_token = %q, want rt-old", got)
		}
		user, _, ok := r.BasicAuth()
		if !ok || user != "cid" {
			t.Errorf("basic auth user = %q ok=%v, want cid", user, ok)
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "at-new",
			"id_token":      "id-new",
			"refresh_token": "rt-new",
			"expires_in":    3600,
		})
	}))
	defer srv.Close()

	store, err := NewCredentialStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cred := OIDCCredential{
		Subject: "local:admin", Issuer: "https://idp.example.com/", ClientID: "cid",
		TokenEndpoint: srv.URL, RefreshToken: "rt-old",
		AccessToken: "at-old", ExpiresAt: time.Now().Add(-time.Hour),
	}
	if err := store.Put(cred); err != nil {
		t.Fatal(err)
	}

	tok, _, err := store.GetValidToken(context.Background(), "local:admin", "https://idp.example.com", "cid", "secret")
	if err != nil {
		t.Fatal(err)
	}
	if tok != "id-new" {
		t.Errorf("token = %q, want refreshed id_token id-new", tok)
	}
	if calls != 1 {
		t.Errorf("token endpoint calls = %d, want 1", calls)
	}
	// Cached now: second call must not hit the endpoint.
	tok2, _, err := store.GetValidToken(context.Background(), "", "https://idp.example.com", "cid", "secret")
	if err != nil || tok2 != "id-new" {
		t.Errorf("cached token = %q, %v", tok2, err)
	}
	if calls != 1 {
		t.Errorf("token endpoint calls after cache = %d, want still 1", calls)
	}
	// Rotation persisted.
	got, ok := store.Get("local:admin", "https://idp.example.com", "cid")
	if !ok || got.RefreshToken != "rt-new" {
		t.Errorf("stored credential after refresh = %+v ok=%v, want rotated rt-new", got, ok)
	}
	if !strings.Contains(got.Issuer, "idp.example.com") || strings.HasSuffix(got.Issuer, "/") {
		t.Errorf("issuer not normalized: %q", got.Issuer)
	}
}

func TestCredentialStoreNotFound(t *testing.T) {
	store, err := NewCredentialStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = store.GetValidToken(context.Background(), "nobody", "https://idp.example.com", "cid", "")
	if err == nil {
		t.Fatal("want not-found error")
	}
}

type fakeCredentialBackend struct {
	creds []OIDCCredential
}

func (f *fakeCredentialBackend) Load(context.Context) ([]OIDCCredential, error) {
	return f.creds, nil
}

func (f *fakeCredentialBackend) Save(_ context.Context, creds []OIDCCredential) error {
	f.creds = creds
	return nil
}

func TestCredentialStoreBackend(t *testing.T) {
	fb := &fakeCredentialBackend{}
	store, err := NewCredentialStoreWithBackend(t.TempDir(), fb)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(OIDCCredential{Subject: "local:admin", Issuer: "https://idp", ClientID: "cid", RefreshToken: "rt"}); err != nil {
		t.Fatal(err)
	}
	if len(fb.creds) != 1 || fb.creds[0].RefreshToken != "rt" {
		t.Fatalf("backend creds = %+v", fb.creds)
	}
	// A second store on the same backend sees the persisted credential.
	reopened, err := NewCredentialStoreWithBackend(t.TempDir(), fb)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.Get("local:admin", "https://idp", "cid"); !ok {
		t.Fatal("credential not loaded from the backend")
	}
}
