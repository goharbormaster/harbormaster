package cmd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResolvePluginSpecViaIndex(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"version": 1,
			"plugins": [
				{"name": "vmware-workstation", "kind": "drydock", "repo": "goharbormaster/drydock-vmware-workstation", "latest": "v1.2.3"},
				{"name": "telegram", "kind": "barrelman", "repo": "goharbormaster/barrelman-telegram", "latest": "v1.0.1"},
				{"name": "mock", "kind": "drydock", "repo": "goharbormaster/drydock-mock"}
			]
		}`))
	}))
	defer srv.Close()
	old := defaultPluginIndexURL
	defaultPluginIndexURL = srv.URL + "/plugins.json"
	defer func() { defaultPluginIndexURL = old }()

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
