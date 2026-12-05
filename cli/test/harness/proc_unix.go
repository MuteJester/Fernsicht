//go:build unix

package harness

import (
	"syscall"
)

func KillGroup(pid int) {
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	_ = syscall.Kill(pid, syscall.SIGKILL)
}

func KillPID(pid int) { _ = syscall.Kill(pid, syscall.SIGKILL) }

func PIDExists(pid int) bool { return syscall.Kill(pid, 0) == nil }
