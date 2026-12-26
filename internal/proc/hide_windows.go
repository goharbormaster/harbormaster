//go:build windows

// Package proc hides console windows of child processes. On a detached or
// background HarborMaster server every external tool (helm, kubectl, git,
// trivy, pluto, ...) would otherwise flash a terminal window on Windows.
package proc

import (
	"os/exec"
	"syscall"
)

// Hide stops cmd from opening a console window.
func Hide(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
}
