package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/config"
)

func TestValidateServeAuth(t *testing.T) {
	tests := []struct {
		name    string
		cfg     config.Config
		wantErr bool
	}{
		{"loopback no auth allowed", config.Config{Addr: "127.0.0.1:8080"}, false},
		{"localhost no auth allowed", config.Config{Addr: "localhost:8080"}, false},
		{"all interfaces no auth refused", config.Config{Addr: ":8080"}, true},
		{"lan ip no auth refused", config.Config{Addr: "192.168.1.5:8080"}, true},
		{"all interfaces with token allowed", config.Config{Addr: ":8080", AuthToken: "t"}, false},
		{"lan ip with login allowed", config.Config{Addr: "192.168.1.5:8080", AuthUsername: "u", AuthPassword: "long-enough-password"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateServeAuth(tt.cfg)
			if tt.wantErr && err == nil {
				t.Error("want error, got nil")
			}
			if !tt.wantErr && err != nil {
				t.Errorf("want nil, got %v", err)
			}
		})
	}
}

func TestValidateTLS(t *testing.T) {
	dir := t.TempDir()
	cert := filepath.Join(dir, "server.crt")
	key := filepath.Join(dir, "server.key")
	for _, p := range []string{cert, key} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := validateTLS(config.Config{}); err != nil {
		t.Errorf("no TLS configured must stay valid HTTP: %v", err)
	}
	if err := validateTLS(config.Config{TLSCertFile: cert}); err == nil {
		t.Error("cert without key must fail")
	}
	if err := validateTLS(config.Config{TLSKeyFile: key}); err == nil {
		t.Error("key without cert must fail")
	}
	if err := validateTLS(config.Config{TLSCertFile: filepath.Join(dir, "missing.crt"), TLSKeyFile: key}); err == nil {
		t.Error("unreadable cert must fail")
	}
	if err := validateTLS(config.Config{TLSCertFile: cert, TLSKeyFile: key}); err != nil {
		t.Errorf("valid pair: %v", err)
	}
}

func TestTLSAddr(t *testing.T) {
	cases := []struct {
		addr string
		tls  bool
		want string
	}{
		{":8080", false, ":8080"},
		{":8080", true, ":8443"},
		{"127.0.0.1:8080", true, "127.0.0.1:8443"},
		{"127.0.0.1:9000", true, "127.0.0.1:9000"},
	}
	for _, c := range cases {
		if got := tlsAddr(c.addr, c.tls); got != c.want {
			t.Errorf("tlsAddr(%q, %v) = %q, want %q", c.addr, c.tls, got, c.want)
		}
	}
}
