package cmd

import (
	"path/filepath"
	"testing"
)

func TestClientConfigContextLifecycleAndResolution(t *testing.T) {
	t.Setenv("HARBORMASTER_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	t.Setenv("HARBORMASTER_SERVER", "")
	t.Setenv("HARBORMASTER_TOKEN", "")
	t.Setenv("HARBORMASTER_COOKIE", "")

	if err := RunConfig([]string{"set-context", "home", "--server", "https://hm.example.com", "--token", "tok-home", "--user", "admin", "--current"}); err != nil {
		t.Fatal(err)
	}
	if err := RunConfig([]string{"set-context", "lab", "--server", "http://127.0.0.1:9999", "--token", "tok-lab"}); err != nil {
		t.Fatal(err)
	}

	cfg, _, err := loadClientConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CurrentContext != "home" {
		t.Fatalf("current = %q, want home", cfg.CurrentContext)
	}
	if len(cfg.Contexts) != 2 {
		t.Fatalf("contexts = %d, want 2", len(cfg.Contexts))
	}

	// Resolution: config context wins over built-in defaults.
	server, token := resolveConnection("", "")
	if server != "https://hm.example.com" || token != "tok-home" {
		t.Errorf("config resolution = %q/%q", server, token)
	}

	// Env wins over config; flags win over env.
	t.Setenv("HARBORMASTER_SERVER", "http://env.invalid:8080")
	t.Setenv("HARBORMASTER_TOKEN", "tok-env")
	server, token = resolveConnection("", "")
	if server != "http://env.invalid:8080" || token != "tok-env" {
		t.Errorf("env resolution = %q/%q", server, token)
	}
	server, token = resolveConnection("http://flag:1", "tok-flag")
	if server != "http://flag:1" || token != "tok-flag" {
		t.Errorf("flag resolution = %q/%q", server, token)
	}
	t.Setenv("HARBORMASTER_SERVER", "")
	t.Setenv("HARBORMASTER_TOKEN", "")

	// use-context switches resolution to the other context.
	if err := RunConfig([]string{"use-context", "lab"}); err != nil {
		t.Fatal(err)
	}
	server, token = resolveConnection("", "")
	if server != "http://127.0.0.1:9999" || token != "tok-lab" {
		t.Errorf("lab resolution = %q/%q", server, token)
	}

	// A forwarded cookie (UI console child) skips the config file.
	t.Setenv("HARBORMASTER_COOKIE", "hm_session=x")
	server, token = resolveConnection("", "")
	t.Setenv("HARBORMASTER_COOKIE", "")
	if server != DefaultAPIURL || token != "" {
		t.Errorf("cookie resolution = %q/%q, want defaults", server, token)
	}

	// Creating a context without --server fails; deleting the current
	// context clears the selection.
	if err := RunConfig([]string{"set-context", "orphan"}); err == nil {
		t.Error("set-context without --server must fail for a new context")
	}
	if err := RunConfig([]string{"delete-context", "lab"}); err != nil {
		t.Fatal(err)
	}
	cfg, _, err = loadClientConfig()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.CurrentContext != "" {
		t.Errorf("current after delete = %q, want cleared", cfg.CurrentContext)
	}
}
