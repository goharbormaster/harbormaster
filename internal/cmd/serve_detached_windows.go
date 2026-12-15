//go:build windows

package cmd

import (
	"os/exec"
	"syscall"
)

// setDetachedProcess puts the child in its own process group with no
// console attached, so it survives the parent/terminal exiting.
func setDetachedProcess(child *exec.Cmd) {
	// 0x00000008 is DETACHED_PROCESS (not exported by syscall).
	child.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | 0x00000008,
	}
}
