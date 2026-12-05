//go:build unix

package jobs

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

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestRunDetachSurvivesParentSession(t *testing.T) {
	dir := JobsDir(t)
	// Start the parent in its own process group (standing in for a
	// terminal session), let it exit, then hang up the whole group the
	// way a closing terminal would. The supervisor must not be in it.
	cmd := exec.Command(Fernsicht(t), "run", "-d", "--", "sh", "-c", "sleep 2; echo done")
	cmd.Env = append(os.Environ(), "FERNSICHT_STATE_DIR="+dir)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var so bytes.Buffer
	cmd.Stdout = &so
	if err := cmd.Run(); err != nil {
		t.Fatalf("run -d: %v (stdout %q)", err, so.String())
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGHUP)

	rec := ReadJob(t, dir, 1)
	if rec.SupervisorPID <= 0 {
		t.Fatalf("no supervisor pid in job.json")
	}
	pgid, err := syscall.Getpgid(rec.SupervisorPID)
	if err == nil && pgid == cmd.Process.Pid {
		t.Errorf("supervisor is in the parent's process group %d", pgid)
	}

	time.Sleep(4 * time.Second)
	got := WaitJob(t, dir, 1, 3*time.Second, "terminal", func(r job.Record) bool { return r.State.Terminal() })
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
	dir := JobsDir(t)
	if _, errOut, code := RunIn(t, dir, "run", "-d", "--", "sleep", "60"); code != 0 {
		t.Fatalf("run -d: exit %d stderr %q", code, errOut)
	}
	rec := ReadJob(t, dir, 1)
	if rec.SupervisorPID <= 0 || rec.PID <= 0 {
		t.Fatalf("pids missing: supervisor %d pid %d", rec.SupervisorPID, rec.PID)
	}
	t.Cleanup(func() { KillGroup(rec.PID) })
	if err := syscall.Kill(rec.SupervisorPID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	WaitJob(t, dir, 1, 5*time.Second, "lost", func(r job.Record) bool { return r.State == job.StateLost })
}
