package supervisor

import (
	"fmt"
	"os"
	"os/exec"
)

// SpawnDetached starts exe with args as a detached process that
// outlives the caller and its terminal session: its stdin is the null
// device and its stdout/stderr are appended to logPath. The process is
// released, not waited for.
func SpawnDetached(exe string, args []string, logPath string) (pid int, err error) {
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		return 0, fmt.Errorf("supervisor: open %s: %w", os.DevNull, err)
	}
	defer devnull.Close()
	logf, err := os.OpenFile(logPath, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return 0, fmt.Errorf("supervisor: open log: %w", err)
	}
	defer logf.Close()

	cmd := exec.Command(exe, args...)
	cmd.Stdin = devnull
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.SysProcAttr = detachAttr()
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("supervisor: start: %w", err)
	}
	pid = cmd.Process.Pid
	_ = cmd.Process.Release()
	return pid, nil
}
