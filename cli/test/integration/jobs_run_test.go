// Integration tests for the local job supervisor: foreground `run`,
// detached `run -d`, `stop`, lost supervisors, removed flags and the
// job_end webhook. Job state is read straight from job.json in the
// test's own FERNSICHT_STATE_DIR.
package integration

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// jobsDir returns a fresh state dir for one test and registers a
// cleanup that kills every still-running supervisor and wrapped
// command recorded in it — even when the test fails half-way. It is
// registered after t.TempDir, so it runs before the dir is removed.
func jobsDir(t *testing.T) string {
	t.Helper()
	fernsicht(t) // skips on windows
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
			killGroup(rec.PID) // the wrapped command and its group
		}
		if rec.SupervisorPID > 0 && rec.SupervisorPID != os.Getpid() {
			killPID(rec.SupervisorPID)
			pids = append(pids, rec.SupervisorPID)
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for _, pid := range pids {
		for time.Now().Before(deadline) && pidExists(pid) {
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// runIn runs the binary with FERNSICHT_STATE_DIR=dir.
func runIn(t *testing.T, dir string, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.Command(fernsicht(t), args...)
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

func readJob(t *testing.T, dir string, id int) *job.Record {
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

// waitJob polls job id until cond holds for its assessed record, or
// fails the test after d.
func waitJob(t *testing.T, dir string, id int, d time.Duration, what string, cond func(job.Record) bool) job.Record {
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

func TestRunForegroundRecordsJob(t *testing.T) {
	dir := jobsDir(t)
	out, errOut, code := runIn(t, dir, "run", "--", "sh", "-c", "echo hi; exit 3")
	if code != 3 {
		t.Fatalf("exit %d, want 3 (stderr %q)", code, errOut)
	}
	if strings.TrimSpace(out) != "hi" {
		t.Errorf("stdout %q, want %q", out, "hi")
	}
	if !strings.Contains(errOut, "[fernsicht] job 1 · status: fernsicht status 1") {
		t.Errorf("stderr missing job banner: %q", errOut)
	}
	rec := readJob(t, dir, 1)
	if rec.State != job.StateFailed || rec.Exit == nil || rec.Exit.Code != 3 {
		t.Fatalf("job.json: state %q exit %+v, want failed/3", rec.State, rec.Exit)
	}
	if len(rec.Tail) == 0 || rec.Tail[len(rec.Tail)-1] != "hi" {
		t.Errorf("tail %q, want last line hi", rec.Tail)
	}
	if rec.SupervisorPID <= 0 || rec.PID <= 0 {
		t.Errorf("pids not recorded: supervisor %d pid %d", rec.SupervisorPID, rec.PID)
	}
	if rec.LogPath != filepath.Join(dir, "jobs", "1", "output.log") {
		t.Errorf("log_path %q", rec.LogPath)
	}
}

func TestRunForegroundQuietSuppressesBanner(t *testing.T) {
	dir := jobsDir(t)
	_, errOut, code := runIn(t, dir, "run", "--quiet", "--", "true")
	if code != 0 || strings.Contains(errOut, "[fernsicht] job") {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
}

func TestRunDetachReturnsImmediately(t *testing.T) {
	dir := jobsDir(t)
	start := time.Now()
	out, errOut, code := runIn(t, dir, "run", "-d", "--name", "sleeper", "--", "sleep", "30")
	took := time.Since(start)
	if code != 0 {
		t.Fatalf("exit %d (stdout %q stderr %q)", code, out, errOut)
	}
	if took > 3*time.Second {
		t.Errorf("run -d took %s, want < 3s", took)
	}
	for _, want := range []string{`job 1 started · "sleeper"`, "fernsicht status 1", "fernsicht wait 1"} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout missing %q: %q", want, out)
		}
	}
	rec := readJob(t, dir, 1)
	if rec.State != job.StateRunning || rec.Name != "sleeper" || rec.SupervisorPID <= 0 {
		t.Errorf("job.json: state %q name %q supervisor %d", rec.State, rec.Name, rec.SupervisorPID)
	}
	if _, errOut, code := runIn(t, dir, "stop", "sleeper"); code != 0 {
		t.Errorf("stop sleeper: exit %d stderr %q", code, errOut)
	}
}

// run -d --json prints the job record, the same object status --json prints.
func TestRunDetachJSON(t *testing.T) {
	dir := jobsDir(t)
	out, errOut, code := runIn(t, dir, "run", "-d", "--json", "--name", "j", "--", "sleep", "30")
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	defer runIn(t, dir, "stop", "j")
	var rec job.Record
	if err := json.Unmarshal([]byte(out), &rec); err != nil {
		t.Fatalf("stdout is not one JSON object: %q (%v)", out, err)
	}
	if rec.ID != 1 || rec.Name != "j" || rec.State != job.StateRunning {
		t.Errorf("record id %d name %q state %q", rec.ID, rec.Name, rec.State)
	}
	st, _, _ := runIn(t, dir, "status", "--json", "j")
	var again job.Record
	if err := json.Unmarshal([]byte(st), &again); err != nil || again.ID != rec.ID {
		t.Errorf("status --json: %q (%v)", st, err)
	}
}

func TestRunJSONNeedsDetach(t *testing.T) {
	_, errOut, code := runIn(t, jobsDir(t), "run", "--json", "--", "true")
	if code != 2 || !strings.Contains(errOut, "--json needs -d") {
		t.Errorf("exit %d stderr %q", code, errOut)
	}
}

// Flags that did not serve long jobs are gone.
func TestTrimmedRunFlagsRejected(t *testing.T) {
	for _, f := range []string{"--label=x", "--unit=x", "--strict", "--strict-magic", "--no-magic",
		"--no-unbuffer", "--webhook=http://127.0.0.1:1", "--output=json"} {
		_, errOut, code := runIn(t, jobsDir(t), "run", f, "--", "true")
		if code != 2 || !strings.Contains(errOut, "flag provided but not defined") {
			t.Errorf("run %s: exit %d stderr %q", f, code, errOut)
		}
	}
}

func TestRunDetachEndsInStartupWindow(t *testing.T) {
	cases := []struct {
		name string
		cmd  []string
		code int
		want string
	}{
		{"false", []string{"false"}, 1, "FAILED (exit 1)"},
		{"true", []string{"true"}, 0, "succeeded"},
		{"nonexistent", []string{"/nonexistent/fernsicht-test-binary"}, 254, "FAILED (exit 254)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := jobsDir(t)
			args := append([]string{"run", "-d", "--"}, tc.cmd...)
			out, errOut, code := runIn(t, dir, args...)
			if code != tc.code {
				t.Fatalf("exit %d, want %d (stdout %q stderr %q)", code, tc.code, out, errOut)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("stdout missing %q: %q", tc.want, out)
			}
			if strings.Contains(out, "started") {
				t.Errorf("claimed started for a job that already ended: %q", out)
			}
		})
	}
}

func TestStopCancelsDetachedJob(t *testing.T) {
	dir := jobsDir(t)
	if _, errOut, code := runIn(t, dir, "run", "-d", "--", "sleep", "60"); code != 0 {
		t.Fatalf("run -d: exit %d stderr %q", code, errOut)
	}
	start := time.Now()
	out, errOut, code := runIn(t, dir, "stop", "1")
	if code != 0 {
		t.Fatalf("stop: exit %d (stdout %q stderr %q)", code, out, errOut)
	}
	if took := time.Since(start); took > 15*time.Second {
		t.Errorf("stop took %s", took)
	}
	if !strings.Contains(out, "canceled") {
		t.Errorf("digest missing canceled: %q", out)
	}
	if rec := readJob(t, dir, 1); rec.State != job.StateCanceled {
		t.Errorf("job.json state %q, want canceled", rec.State)
	}
	// Stopping a finished job just prints its digest.
	out, _, code = runIn(t, dir, "stop", "1")
	if code != 0 || !strings.Contains(out, "canceled") {
		t.Errorf("second stop: exit %d stdout %q", code, out)
	}
}

func TestStopUnknownJob(t *testing.T) {
	dir := jobsDir(t)
	_, errOut, code := runIn(t, dir, "stop", "nosuch")
	if code != 64 || !strings.Contains(errOut, `[fernsicht] error: no job "nosuch"`) {
		t.Errorf("exit %d stderr %q", code, errOut)
	}
}

// The 0.1 server flags are gone: rejected like any unknown flag.
func TestRemovedServerFlagsRejected(t *testing.T) {
	for _, f := range []string{"--server-url=x", "--join-secret=x", "--max-viewers=3", "--share",
		"--qr", "--no-qr", "--copy-url", "--url-file=x", "--no-fail-on-bridge"} {
		_, errOut, code := runIn(t, jobsDir(t), "run", f, "--", "true")
		if code != 2 || !strings.Contains(errOut, "flag provided but not defined") {
			t.Errorf("run %s: exit %d stderr %q", f, code, errOut)
		}
	}
	_, errOut, code := runIn(t, jobsDir(t), "doctor", "--server-url=x")
	if code != 2 || !strings.Contains(errOut, "flag provided but not defined") {
		t.Errorf("doctor --server-url: exit %d stderr %q", code, errOut)
	}
}

func TestWebhookJobEndPayload(t *testing.T) {
	var mu sync.Mutex
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, b)
		mu.Unlock()
	}))
	defer srv.Close()

	conf := notifyConfig(t, `webhook = "`+srv.URL+`"`)
	if _, errOut, code := runIn(t, jobsDir(t), "run", "--config", conf, "--notify", "--", "true"); code != 0 {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 1 {
		t.Fatalf("got %d webhook POSTs, want 1", len(bodies))
	}
	var p struct {
		Event string     `json:"event"`
		Job   job.Record `json:"job"`
	}
	if err := json.Unmarshal(bodies[0], &p); err != nil {
		t.Fatalf("payload %q: %v", bodies[0], err)
	}
	if p.Event != "job_end" || p.Job.State != job.StateSucceeded || p.Job.ID != 1 {
		t.Errorf("payload event %q state %q id %d", p.Event, p.Job.State, p.Job.ID)
	}
}

func TestURLCommandGone(t *testing.T) {
	_, errOut, code := run(t, "url")
	if code != 2 || !strings.Contains(errOut, `unknown command "url"`) {
		t.Errorf("exit %d stderr %q", code, errOut)
	}
}

// A detached job that ends inside the startup window still answers in
// JSON when --json is set: its final record, no human digest.
func TestRunDetachJSONEndsInStartupWindow(t *testing.T) {
	cases := []struct {
		cmd   []string
		code  int
		state job.State
		exit  int
	}{
		{[]string{"true"}, 0, job.StateSucceeded, 0},
		{[]string{"false"}, 1, job.StateFailed, 1},
	}
	for _, tc := range cases {
		t.Run(tc.cmd[0], func(t *testing.T) {
			dir := jobsDir(t)
			args := append([]string{"run", "-d", "--json", "--"}, tc.cmd...)
			out, errOut, code := runIn(t, dir, args...)
			if code != tc.code {
				t.Fatalf("exit %d, want %d (stdout %q stderr %q)", code, tc.code, out, errOut)
			}
			var rec job.Record
			if err := json.Unmarshal([]byte(out), &rec); err != nil {
				t.Fatalf("stdout is not one JSON object: %q (%v)", out, err)
			}
			if rec.ID != 1 || rec.State != tc.state || rec.Exit == nil || rec.Exit.Code != tc.exit {
				t.Errorf("record %s", out)
			}
		})
	}
}

// A detached supervisor that cannot record the job must not run the
// command invisibly (it would be reported lost and rerun by agents): it
// marks the job failed with exit 255 and exits 255 without running it.
func TestSuperviseRecorderFailureIsFatal(t *testing.T) {
	dir := jobsDir(t)
	st, err := job.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	rec := &job.Record{Label: "x", State: job.StateStarting, StartedAt: now, HeartbeatAt: now}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	// output.log as a directory: the recorder cannot open its log,
	// while job.json stays writable.
	if err := os.Mkdir(filepath.Join(st.JobDir(rec.ID), "output.log"), 0o700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "ran")
	_, errOut, code := runIn(t, dir, "__supervise", "--job", "1", "--state-dir", dir, "--", "sh", "-c", "touch "+marker)
	if code != 255 {
		t.Fatalf("exit %d, want 255 (stderr %q)", code, errOut)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Error("the command ran unrecorded")
	}
	got := readJob(t, dir, 1)
	if got.State != job.StateFailed || got.Exit == nil || got.Exit.Code != 255 || got.Error == "" || got.EndedAt == nil {
		t.Errorf("job.json: state %q exit %+v error %q", got.State, got.Exit, got.Error)
	}
}
