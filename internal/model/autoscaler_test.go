package model

import "testing"

func TestNodeAutoscalerConfigValidate(t *testing.T) {
	valid := []NodeAutoscalerConfig{
		{},
		{Enabled: true},
		{Enabled: true, MinWorkers: 1, MaxWorkers: 1},
		{MinWorkers: 0, MaxWorkers: 0}, // 0 max = unlimited
		{ScaleUpUtilizationPercent: 100, ScaleDownUtilizationPercent: 100},
	}
	for _, cfg := range valid {
		if err := cfg.Validate(); err != nil {
			t.Errorf("Validate(%+v) = %v, want nil", cfg, err)
		}
	}

	invalid := []NodeAutoscalerConfig{
		{MinWorkers: -1},
		{MaxWorkers: -1},
		{MinWorkers: 3, MaxWorkers: 2},
		{PendingThresholdMinutes: -1},
		{CooldownMinutes: -1},
		{ScaleUpUtilizationPercent: 101},
		{ScaleDownUtilizationPercent: 101},
	}
	for _, cfg := range invalid {
		if err := cfg.Validate(); err == nil {
			t.Errorf("Validate(%+v) = nil, want error", cfg)
		}
	}
}

func TestClusterConfigValidateIncludesAutoscaler(t *testing.T) {
	cfg := DefaultClusterConfig()
	cfg.NodeAutoscaler = NodeAutoscalerConfig{MinWorkers: 5, MaxWorkers: 2}
	if err := cfg.Validate(); err == nil {
		t.Error("cluster config with min>max autoscaler must fail validation")
	}
}

func TestNodeAutoscalerEffectiveDefaults(t *testing.T) {
	var cfg NodeAutoscalerConfig
	if got := cfg.PendingThreshold().Minutes(); got != DefaultAutoscalerPendingThresholdMinutes {
		t.Errorf("PendingThreshold = %v min, want %d", got, DefaultAutoscalerPendingThresholdMinutes)
	}
	if got := cfg.Cooldown().Minutes(); got != DefaultAutoscalerCooldownMinutes {
		t.Errorf("Cooldown = %v min, want %d", got, DefaultAutoscalerCooldownMinutes)
	}
	if got := cfg.ScaleUpUtilization(); got != DefaultAutoscalerScaleUpUtilPercent {
		t.Errorf("ScaleUpUtilization = %v, want %d", got, DefaultAutoscalerScaleUpUtilPercent)
	}
	if got := cfg.ScaleDownUtilization(); got != DefaultAutoscalerScaleDownUtilPercent {
		t.Errorf("ScaleDownUtilization = %v, want %d", got, DefaultAutoscalerScaleDownUtilPercent)
	}
	cfg.PendingThresholdMinutes = 7
	if got := cfg.PendingThreshold().Minutes(); got != 7 {
		t.Errorf("explicit PendingThreshold = %v min, want 7", got)
	}
}
