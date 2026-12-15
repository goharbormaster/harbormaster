package drydocks

import (
	"testing"

	"github.com/goharbormaster/harbormaster/internal/model"
)

func TestResolveMaxConcurrentVMOperations(t *testing.T) {
	tests := []struct {
		name string
		cfg  model.PluginConfig
		want int
	}{
		{"missing defaults to 1", model.PluginConfig{}, 1},
		{"empty defaults to 1", model.PluginConfig{Additional: map[string]string{MaxConcurrentVMOperationsKey: ""}}, 1},
		{"invalid defaults to 1", model.PluginConfig{Additional: map[string]string{MaxConcurrentVMOperationsKey: "abc"}}, 1},
		{"zero defaults to 1", model.PluginConfig{Additional: map[string]string{MaxConcurrentVMOperationsKey: "0"}}, 1},
		{"negative defaults to 1", model.PluginConfig{Additional: map[string]string{MaxConcurrentVMOperationsKey: "-3"}}, 1},
		{"explicit 1", model.PluginConfig{Additional: map[string]string{MaxConcurrentVMOperationsKey: "1"}}, 1},
		{"explicit 4", model.PluginConfig{Additional: map[string]string{MaxConcurrentVMOperationsKey: "4"}}, 4},
		{"spaces trimmed", model.PluginConfig{Additional: map[string]string{MaxConcurrentVMOperationsKey: " 3 "}}, 3},
		{"clamped to upper bound", model.PluginConfig{Additional: map[string]string{MaxConcurrentVMOperationsKey: "99"}}, maxVMOperationsUpperBound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveMaxConcurrentVMOperations(tt.cfg); got != tt.want {
				t.Errorf("resolveMaxConcurrentVMOperations(%v) = %d, want %d", tt.cfg.Additional, got, tt.want)
			}
		})
	}
}
