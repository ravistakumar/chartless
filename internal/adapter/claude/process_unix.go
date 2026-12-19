// This file is shared: internal/adapter/claude and internal/adapter/codex hold identical copies, but for
// the package line. TestSharedFiles in the claude package checks it. Change both.

//go:build unix

package claude

import (
	"os/exec"
	"syscall"
)

// ownGroup starts the program in a new process group whose id is its own process id.
func ownGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// interruptGroup sends an interrupt (SIGINT) to every process in the program's group.
func interruptGroup(cmd *exec.Cmd) {
	signalGroup(cmd, syscall.SIGINT)
}

// killGroup kills every process in the program's group.
func killGroup(cmd *exec.Cmd) {
	signalGroup(cmd, syscall.SIGKILL)
}

func signalGroup(cmd *exec.Cmd, sig syscall.Signal) {
	if cmd.Process == nil || cmd.Process.Pid <= 1 {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, sig) // ESRCH: the group is already gone
}
