package backend

import (
	"os"
	"testing"

	"github.com/goharbormaster/harbormaster/internal/quartermaster"
)

// TestMain supplies a fixed test credential-vault key when the
// environment has none: the vault fails closed without
// HARBORMASTER_QUARTERMASTER_KEY, and backend tests construct full
// servers (which open the vault).
func TestMain(m *testing.M) {
	if os.Getenv(quartermaster.EnvKey) == "" && os.Getenv(quartermaster.EnvKeyFile) == "" {
		_ = os.Setenv(quartermaster.EnvKey, "abababababababababababababababababababababababababababababababab")
	}
	os.Exit(m.Run())
}
