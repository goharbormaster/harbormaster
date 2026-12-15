//go:build !windows

package cmd

import (
	"os/exec"
	"syscall"
)

// setDetachedProcess starts the child in a new session (setsid), so it
// survives the parent/terminal exiting and ignores hangup signals.
func setDetachedProcess(child *exec.Cmd) {
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
