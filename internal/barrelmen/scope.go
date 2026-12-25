package barrelmen

import (
	"fmt"
	"strings"

	"github.com/goharbormaster/harbormaster/internal/model"
)

// RedactedBarrelmanSecret is the sentinel served instead of a stored
// secret-looking connection value (must match settings.RedactedSecret);
// submitting it back — or an empty value — means "keep the existing".
const RedactedBarrelmanSecret = "********"

// IsSecretBarrelmanKey reports whether a connection key looks
// credential-bearing (mirrors the settings/plugin redaction heuristic).
func IsSecretBarrelmanKey(key string) bool {
	k := strings.ToLower(key)
	for _, marker := range []string{"password", "secret", "token", "credential", "api_key", "apikey", "api-key"} {
		if strings.Contains(k, marker) {
			return true
		}
	}
	return false
}

// RedactBarrelmanScopeConfig returns a copy whose secret-looking
// connection values are replaced by RedactedBarrelmanSecret.
func RedactBarrelmanScopeConfig(cfg model.BarrelmanScopeConfig) model.BarrelmanScopeConfig {
	out := cfg.Clone()
	for _, values := range out.Configs {
		for key, value := range values {
			if value != "" && IsSecretBarrelmanKey(key) {
				values[key] = RedactedBarrelmanSecret
			}
		}
	}
	return out
}

// MergeBarrelmanScopeSecrets returns incoming with secret-looking
// values that were submitted empty or as the redaction sentinel
// restored from existing (write-only secret semantics, like the
// global settings barrelmen section).
func MergeBarrelmanScopeSecrets(incoming, existing model.BarrelmanScopeConfig) model.BarrelmanScopeConfig {
	if len(existing.Configs) == 0 {
		return incoming
	}
	out := incoming
	if out.Configs == nil {
		out.Configs = make(map[string]map[string]string, len(existing.Configs))
	}
	for name, existingValues := range existing.Configs {
		values, ok := out.Configs[name]
		if !ok {
			continue // barrelman not submitted: do not resurrect its config
		}
		for key, existingValue := range existingValues {
			if !IsSecretBarrelmanKey(key) {
				continue
			}
			if v, present := values[key]; !present || v == "" || v == RedactedBarrelmanSecret {
				values[key] = existingValue
			}
		}
		out.Configs[name] = values
	}
	return out
}

// MaxReminderIntervalMinutes caps a scope's reminder interval at
// seven days; 0 disables reminders for the scope.
const MaxReminderIntervalMinutes = 10080

// ValidateReminderInterval checks a reminder interval (minutes).
func ValidateReminderInterval(minutes int) error {
	if minutes < 0 || minutes > MaxReminderIntervalMinutes {
		return fmt.Errorf("must be 0 (off) or between 1 and %d minutes", MaxReminderIntervalMinutes)
	}
	return nil
}

// ValidateBarrelmanScopeConfig checks every per-barrelman message
// template in a scope config parses.
func ValidateBarrelmanScopeConfig(cfg model.BarrelmanScopeConfig) error {
	if err := ValidateReminderInterval(cfg.ReminderIntervalMinutes); err != nil {
		return fmt.Errorf("reminderIntervalMinutes: %w", err)
	}
	for name, values := range cfg.Configs {
		if tmpl := strings.TrimSpace(values["template"]); tmpl != "" {
			if err := ParseBarrelmanTemplate(tmpl); err != nil {
				return fmt.Errorf("barrelmen.configs[%q].template: %w", name, err)
			}
		}
	}
	return nil
}
