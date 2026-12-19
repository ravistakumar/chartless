// This file is shared: internal/adapter/claude and internal/adapter/codex hold identical copies, but for
// the package line. TestSharedFiles in the claude package checks it. Change both.

//go:build !unix

package claude

import "os/exec"

// ownGroup does nothing where there are no process groups.
func ownGroup(cmd *exec.Cmd) {}

// interruptGroup kills the program alone: there is no interrupt to send here.
func interruptGroup(cmd *exec.Cmd) {
	killGroup(cmd)
}

// killGroup kills the program alone where there are no process groups.
func killGroup(cmd *exec.Cmd) {
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
