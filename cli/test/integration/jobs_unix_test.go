//go:build unix

package integration

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

func killGroup(pid int) {
	_ = syscall.Kill(-pid, syscall.SIGKILL)
	_ = syscall.Kill(pid, syscall.SIGKILL)
}

func killPID(pid int) { _ = syscall.Kill(pid, syscall.SIGKILL) }

func pidExists(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestRunDetachSurvivesParentSession(t *testing.T) {
	dir := jobsDir(t)
	// Start the parent in its own process group (standing in for a
	// terminal session), let it exit, then hang up the whole group the
	// way a closing terminal would. The supervisor must not be in it.
	cmd := exec.Command(fernsicht(t), "run", "-d", "--", "sh", "-c", "sleep 2; echo done")
	cmd.Env = append(os.Environ(), "FERNSICHT_STATE_DIR="+dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var so bytes.Buffer
	cmd.Stdout = &so
	if err := cmd.Run(); err != nil {
		t.Fatalf("run -d: %v (stdout %q)", err, so.String())
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)

	rec := readJob(t, dir, 1)
	if rec.SupervisorPID <= 0 {
		t.Fatalf("no supervisor pid in job.json")
	}
	pgid, err := syscall.Getpgid(rec.SupervisorPID)
	if err == nil && pgid == cmd.Process.Pid {
		t.Errorf("supervisor is in the parent's process group %d", pgid)
	}

	time.Sleep(4 * time.Second)
	got := waitJob(t, dir, 1, 3*time.Second, "terminal", func(r job.Record) bool { return r.State.Terminal() })
	if got.State != job.StateSucceeded {
		t.Fatalf("state %q, want succeeded", got.State)
	}
	logData, err := os.ReadFile(filepath.Join(dir, "jobs", "1", "output.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logData), "done") {
		t.Errorf("output.log missing %q: %q", "done", logData)
	}
}

func TestSupervisorKilledBecomesLost(t *testing.T) {
	dir := jobsDir(t)
	if _, errOut, code := runIn(t, dir, "run", "-d", "--", "sleep", "60"); code != 0 {
		t.Fatalf("run -d: exit %d stderr %q", code, errOut)
	}
	rec := readJob(t, dir, 1)
	if rec.SupervisorPID <= 0 || rec.PID <= 0 {
		t.Fatalf("pids missing: supervisor %d pid %d", rec.SupervisorPID, rec.PID)
	}
	t.Cleanup(func() { killGroup(rec.PID) })
	if err := syscall.Kill(rec.SupervisorPID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	waitJob(t, dir, 1, 5*time.Second, "lost", func(r job.Record) bool { return r.State == job.StateLost })
}
