package jobs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestRmEndedJob(t *testing.T) {
	dir := JobsDir(t)
	if _, _, code := RunIn(t, dir, "run", "--name", "done", "--", "true"); code != 0 {
		t.Fatal("run failed")
	}
	out, errOut, code := RunIn(t, dir, "rm", "done")
	if code != 0 || strings.TrimSpace(out) != `removed job 1 "done"` {
		t.Fatalf("rm: exit %d %q %q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "jobs", "1")); !os.IsNotExist(err) {
		t.Errorf("job dir still there: %v", err)
	}
	if _, _, code := RunIn(t, dir, "status", "1"); code != 64 {
		t.Errorf("status of a removed job: exit %d", code)
	}
	// Numbers are not reused after a removal.
	RunIn(t, dir, "run", "--", "true")
	if rec := ReadJob(t, dir, 2); rec.ID != 2 {
		t.Errorf("next job id %d", rec.ID)
	}
}

// A running job is stopped first, then removed.
func TestRmRunningJobStopsItFirst(t *testing.T) {
	dir := JobsDir(t)
	if _, errOut, code := RunIn(t, dir, "run", "-d", "--name", "long", "--", "sleep", "60"); code != 0 {
		t.Fatalf("run -d: %s", errOut)
	}
	rec := WaitJob(t, dir, 1, 10*time.Second, "running", func(r job.Record) bool { return r.PID > 0 })
	conf := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(conf, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, code := RunIn(t, dir, "rm", "1", "--state-dir", dir, "--config", conf)
	if code != 0 || !strings.Contains(out, `removed job 1 "long"`) {
		t.Fatalf("rm: exit %d %q %q", code, out, errOut)
	}
	if !strings.Contains(out, "stopped") {
		t.Errorf("rm did not say it stopped the job: %q", out)
	}
	if PIDExists(rec.PID) || PIDExists(rec.SupervisorPID) {
		t.Errorf("command %d or supervisor %d still runs", rec.PID, rec.SupervisorPID)
	}
	if _, err := os.Stat(filepath.Join(dir, "jobs", "1")); !os.IsNotExist(err) {
		t.Errorf("job dir still there: %v", err)
	}
}

func TestRmSeveralAndUnknown(t *testing.T) {
	dir := JobsDir(t)
	RunIn(t, dir, "run", "--", "true")
	RunIn(t, dir, "run", "--", "true")
	out, errOut, code := RunIn(t, dir, "rm", "1", "nope", "2")
	if code != 64 || !strings.Contains(errOut, `no job "nope"`) {
		t.Errorf("exit %d stderr %q", code, errOut)
	}
	if !strings.Contains(out, "removed job 1") || !strings.Contains(out, "removed job 2") {
		t.Errorf("stdout %q", out)
	}
	if _, _, code := RunIn(t, dir, "rm"); code != 64 {
		t.Errorf("rm without a job: exit %d", code)
	}
}

// Refs are resolved before anything is deleted: `rm 3 last` removes job
// 3 once, not job 3 and then the new "last".
func TestRmResolvesEveryRefFirst(t *testing.T) {
	dir := JobsDir(t)
	for _, n := range []string{"a", "b", "c"} {
		RunIn(t, dir, "run", "--name", n, "--", "true")
	}
	out, errOut, code := RunIn(t, dir, "rm", "3", "last", "c")
	if code != 0 || strings.Count(out, "removed job") != 1 || !strings.Contains(out, `removed job 3 "c"`) {
		t.Fatalf("rm 3 last c: exit %d %q %q", code, out, errOut)
	}
	if rec := ReadJob(t, dir, 2); rec.Name != "b" {
		t.Errorf("job 2 = %+v", rec)
	}
}

// An old job's supervisor PID may belong to another process by now: rm
// must not wait on it.
func TestRmOfAnOldJobDoesNotWaitOnItsPID(t *testing.T) {
	dir := JobsDir(t)
	RunIn(t, dir, "run", "--", "true")
	p := filepath.Join(dir, "jobs", "1", "job.json")
	var rec map[string]any
	data, _ := os.ReadFile(p)
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatal(err)
	}
	rec["supervisor_pid"] = os.Getpid() // alive: this test process
	rec["ended_at"] = time.Now().Add(-time.Hour).Format(time.RFC3339Nano)
	data, _ = json.Marshal(rec)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if _, errOut, code := RunIn(t, dir, "rm", "1"); code != 0 {
		t.Fatalf("rm: %d %s", code, errOut)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("rm took %s", took)
	}
}
