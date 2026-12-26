package cmd

import (
	"reflect"
	"testing"
)

func TestStripDetachedFlag(t *testing.T) {
	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{"bare flag dropped", []string{"--detached", "--addr", ":8080"}, []string{"--addr", ":8080"}},
		{"equals true dropped", []string{"--addr=:8080", "--detached=true", "--data-dir", "/tmp"}, []string{"--addr=:8080", "--data-dir", "/tmp"}},
		{"equals false dropped", []string{"--detached=false", "--addr", ":8080"}, []string{"--addr", ":8080"}},
		{"single dash dropped", []string{"-detached", "-addr", ":8080"}, []string{"-addr", ":8080"}},
		{"after terminator kept", []string{"--addr", ":8080", "--", "--detached"}, []string{"--addr", ":8080", "--", "--detached"}},
		{"no flag unchanged", []string{"--addr", ":8080"}, []string{"--addr", ":8080"}},
		{"empty", nil, []string{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stripDetachedFlag(tt.in)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("stripDetachedFlag(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestAddrToHealthURL(t *testing.T) {
	tests := []struct {
		addr string
		want string
	}{
		{":8080", "http://127.0.0.1:8080/healthz"},
		{"127.0.0.1:8080", "http://127.0.0.1:8080/healthz"},
		{"0.0.0.0:18081", "http://127.0.0.1:18081/healthz"},
		{"localhost:8080", "http://localhost:8080/healthz"},
		{"[::1]:8080", "http://[::1]:8080/healthz"},
		{"garbage", "http://127.0.0.1:8080/healthz"},
	}
	for _, tt := range tests {
		if got := addrToHealthURL(tt.addr); got != tt.want {
			t.Errorf("addrToHealthURL(%q) = %q, want %q", tt.addr, got, tt.want)
		}
	}
}

func TestDetachedAddrFollowsTLSDefaultPort(t *testing.T) {
	t.Setenv("HARBORMASTER_TLS_CERT_FILE", "")
	tests := []struct {
		name string
		args []string
		addr string
		want string
	}{
		{"plain http keeps addr", []string{"--addr", ":8080"}, ":8080", ":8080"},
		{"tls flag moves 8080 to 8443", []string{"--tls-cert", "cert.pem", "--tls-key", "key.pem"}, ":8080", ":8443"},
		{"tls equals form", []string{"--tls-cert=cert.pem"}, "127.0.0.1:8080", "127.0.0.1:8443"},
		{"tls keeps custom port", []string{"--tls-cert", "cert.pem"}, ":9090", ":9090"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := detachedAddr(tt.args, tt.addr); got != tt.want {
				t.Errorf("detachedAddr(%q, %q) = %q, want %q", tt.args, tt.addr, got, tt.want)
			}
		})
	}
	t.Setenv("HARBORMASTER_TLS_CERT_FILE", "cert.pem")
	if got := detachedAddr(nil, ":8080"); got != ":8443" {
		t.Errorf("env TLS cert: detachedAddr(:8080) = %q, want :8443", got)
	}
}

func TestFlagValue(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
		ok   bool
	}{
		{"space form", []string{"--data-dir", "/tmp/x"}, "/tmp/x", true},
		{"equals form", []string{"--data-dir=/tmp/y"}, "/tmp/y", true},
		{"single dash", []string{"-data-dir", "/tmp/z"}, "/tmp/z", true},
		{"missing", []string{"--addr", ":8080"}, "", false},
		{"after terminator ignored", []string{"--", "--data-dir", "/tmp/no"}, "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := flagValue(tt.args, "data-dir")
			if got != tt.want || ok != tt.ok {
				t.Errorf("flagValue(%q) = %q,%v want %q,%v", tt.args, got, ok, tt.want, tt.ok)
			}
		})
	}
}
