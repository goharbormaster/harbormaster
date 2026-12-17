package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFileStoreRoundtrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "settings.json")
	store, err := OpenStore("", path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	defer store.Close()
	if store.SQL() {
		t.Fatal("empty DSN must select the file store")
	}
	st, exists, err := store.Load()
	if err != nil || exists {
		t.Fatalf("Load missing = exists:%v err:%v, want false/nil", exists, err)
	}
	st.Server.Addr = "127.0.0.1:9999"
	st.Auth.TokenGroup = "operators"
	if err := store.Save(st); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, exists, err := store.Load()
	if err != nil || !exists {
		t.Fatalf("Load saved = exists:%v err:%v", exists, err)
	}
	if got.Server.Addr != "127.0.0.1:9999" || got.Auth.TokenGroup != "operators" {
		t.Errorf("round-trip = %+v", got)
	}
}

func TestOpenStoreUnsupportedScheme(t *testing.T) {
	if _, err := OpenStore("redis://127.0.0.1:6379", filepath.Join(t.TempDir(), "settings.json")); err == nil {
		t.Fatal("expected error for unsupported scheme")
	}
}

func TestSQLStoreRoundtripIntegration(t *testing.T) {
	cases := []struct {
		name string
		env  string
		dsn  func(string) string
	}{
		{"postgres", "HM_TEST_PG_DSN", func(dsn string) string { return dsn }},
		{"mysql", "HM_TEST_MYSQL_DSN", func(dsn string) string { return "mysql://" + dsn }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := os.Getenv(tc.env)
			if raw == "" {
				t.Skipf("%s not set; skipping SQL settings integration test", tc.env)
			}
			dir := t.TempDir()
			store, err := OpenStore(tc.dsn(raw), filepath.Join(dir, "settings.json"))
			if err != nil {
				t.Fatalf("OpenStore: %v", err)
			}
			defer store.Close()
			if !store.SQL() {
				t.Fatal("SQL DSN must select the SQL store")
			}
			wantAddr := fmt.Sprintf("127.0.0.1:%d", time.Now().UnixNano()%50000+10000)
			st := Default()
			st.Server.Addr = wantAddr
			if err := store.Save(st); err != nil {
				t.Fatalf("Save: %v", err)
			}
			got, exists, err := store.Load()
			if err != nil || !exists {
				t.Fatalf("Load = exists:%v err:%v", exists, err)
			}
			if got.Server.Addr != wantAddr {
				t.Errorf("round-trip addr = %q, want %q", got.Server.Addr, wantAddr)
			}
		})
	}
}
