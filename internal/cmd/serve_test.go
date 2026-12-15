package cmd

import (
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
