//go:build unix

package supervisor

import "syscall"

// detachAttr puts the supervisor in a new session (and so a new process
// group without a controlling terminal): closing the caller's terminal
// or killing its process group does not reach it.
func detachAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setsid: true}
}
