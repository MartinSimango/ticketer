//go:build !windows

package agents

import (
	"os/exec"
	"syscall"
)

// ownSession keeps what ends the daemon, such as Ctrl+C or launchd, from ending
// the agent.
func ownSession(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// terminate asks a process of ownSession, and all that it started, to end.
func terminate(pid int) { _ = syscall.Kill(-pid, syscall.SIGTERM) }

// kill ends a process of ownSession, and all that it started.
func kill(pid int) { _ = syscall.Kill(-pid, syscall.SIGKILL) }
