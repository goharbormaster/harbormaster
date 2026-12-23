//go:build !windows

// Package proc hides console windows of child processes (no-op outside
// Windows).
package proc

import "os/exec"

// Hide is a no-op outside Windows.
func Hide(_ *exec.Cmd) {}
