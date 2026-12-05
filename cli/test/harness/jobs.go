package harness

import (
	"bytes"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// JobsDir returns a fresh state dir for one test and registers a
// cleanup that kills every still-running supervisor and wrapped
// command recorded in it — even when the test fails half-way. It is
// registered after t.TempDir, so it runs before the dir is removed.
func JobsDir(t *testing.T) string {
	t.Helper()
	Fernsicht(t) // skips on windows
	dir := t.TempDir()
	t.Cleanup(func() { killJobs(t, dir) })
	return dir
}

func killJobs(t *testing.T, dir string) {
	st, err := job.Open(dir)
	if err != nil {
		return
	}
	recs, _ := st.List()
	var pids []int
	for _, rec := range recs {
		if rec.State.Terminal() {
			continue
		}
		if rec.PID > 0 {
			KillGroup(rec.PID) // the wrapped command and its group
		}
		if rec.SupervisorPID > 0 && rec.SupervisorPID != os.Getpid() {
			KillPID(rec.SupervisorPID)
			pids = append(pids, rec.SupervisorPID)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for _, pid := range pids {
		for time.Now().Before(deadline) && PIDExists(pid) {
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// RunIn runs the binary with FERNSICHT_STATE_DIR=dir.
func RunIn(t *testing.T, dir string, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.Command(Fernsicht(t), args...)
	cmd.Env = append(os.Environ(), "FERNSICHT_STATE_DIR="+dir)
	var so, se bytes.Buffer
	cmd.Stdout, cmd.Stderr = &so, &se
	err := cmd.Run()
	if err != nil {
		ee, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatalf("running binary: %v", err)
		}
		exitCode = ee.ExitCode()
	}
	return so.String(), se.String(), exitCode
}

func ReadJob(t *testing.T, dir string, id int) *job.Record {
	t.Helper()
	st, err := job.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := st.Read(id)
	if err != nil {
		t.Fatalf("read job %d: %v", id, err)
	}
	return rec
}

// WaitJob polls job id until cond holds for its assessed record, or
// fails the test after d.
func WaitJob(t *testing.T, dir string, id int, d time.Duration, what string, cond func(job.Record) bool) job.Record {
	t.Helper()
	st, err := job.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(d)
	var last job.Record
	for {
		if rec, err := st.Read(id); err == nil {
			last = job.Assess(*rec, time.Now(), job.LocalProbe())
			if cond(last) {
				return last
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("job %d: %s not reached within %s; last state %q", id, what, d, last.State)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
