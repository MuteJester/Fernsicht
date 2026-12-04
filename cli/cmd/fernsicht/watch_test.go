package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

func TestWatchJobLost(t *testing.T) {
	st, err := job.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-10 * time.Minute)
	rec := &job.Record{Schema: 1, Name: "x", State: job.StateRunning, StartedAt: old, HeartbeatAt: old, Host: localHost()}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	lostCheckEvery = 50 * time.Millisecond
	defer func() { lostCheckEvery = 5 * time.Second }()
	var buf bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- watchJob(st, rec, 10, &buf) }()
	select {
	case code := <-done:
		if code != 2 || !strings.Contains(buf.String(), "LOST") {
			t.Fatalf("code %d out %q", code, buf.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watchJob did not return for a lost job")
	}
}

// watchFixture writes events (as JSON lines) for a record in the given
// state and returns the watchJob output and code.
func watchFixture(t *testing.T, every int, state job.State, stallSec float64, events []string) (string, int) {
	t.Helper()
	st, err := job.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rec := &job.Record{Schema: 1, Name: "x", State: state, StartedAt: time.Now().Add(-time.Minute),
		HeartbeatAt: time.Now(), Host: localHost(), StallWindowSec: stallSec,
		Progress: &job.Progress{Unit: "samples"}}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(st.JobDir(rec.ID), "events.jsonl"), []byte(strings.Join(events, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- watchJob(st, rec, every, &buf) }()
	select {
	case code := <-done:
		return buf.String(), code
	case <-time.After(5 * time.Second):
		t.Fatal("watchJob hung")
	}
	return "", 0
}

func ev(sec int, typ, extra string) string {
	ts := time.Date(2026, 1, 1, 10, 0, sec, 0, time.UTC).Format(time.RFC3339)
	if extra != "" {
		extra = "," + extra
	}
	return `{"t":"` + ts + `","type":"` + typ + `"` + extra + `}`
}

func TestWatchJumpTasksStallETA(t *testing.T) {
	out, code := watchFixture(t, 10, job.StateSucceeded, 0, []string{
		ev(0, "start", ""),
		ev(1, "progress", `"fraction":0.05,"n":5,"total":100`),
		ev(2, "progress", `"fraction":0.45,"n":45,"total":100`), // jump 5 -> 45: one line
		ev(3, "stall", ""),
		ev(4, "resume", ""),
		ev(5, "progress", `"fraction":1,"n":100,"total":100`),
		ev(6, "task_start", `"label":"two"`),
		ev(7, "progress", `"fraction":0.2,"n":20,"total":100`), // restart: milestones resume
		ev(8, "end", `"state":"succeeded","exit_code":0`),
	})
	if code != 0 {
		t.Fatalf("code %d\n%s", code, out)
	}
	for _, want := range []string{"45% (45/100 samples)", "STALLED\n", "resumed", "100% (100/100", `task "two"`, "20% (20/100"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q\n%s", want, out)
		}
	}
	if strings.Contains(out, "40%") || strings.Contains(out, "ETA 0s") || strings.Contains(out, "for \n") {
		t.Errorf("bad output\n%s", out)
	}
	if n := strings.Count(out, "% ("); n != 3 {
		t.Errorf("want 3 progress lines, got %d\n%s", n, out)
	}
	// 45% line: baseline at 5% @1s, 1s elapsed -> remaining 1.375s => ETA 1s; the
	// 100% line has no ETA. Sub-second remaining must be omitted:
	out, _ = watchFixture(t, 50, job.StateSucceeded, 0, []string{
		ev(0, "start", ""),
		ev(1, "progress", `"fraction":0.1,"n":10,"total":100`),
		ev(2, "progress", `"fraction":0.9,"n":90,"total":100`),
		ev(3, "end", `"state":"succeeded","exit_code":0`),
	})
	if !strings.Contains(out, "90% (90/100 samples)\n") {
		t.Errorf("ETA under 1s should be omitted\n%s", out)
	}
}

// A job that ended without ever writing events.jsonl (e.g. "could not
// start supervisor") must not make watch hang: it prints the final
// digest and returns the job's wait code.
func TestWatchJobTerminalWithoutEvents(t *testing.T) {
	st, err := job.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	rec := &job.Record{Schema: 1, Name: "x", State: job.StateFailed, StartedAt: now, HeartbeatAt: now,
		EndedAt: &now, Host: localHost(), Exit: &job.Exit{Code: 254}, Error: "could not start supervisor: boom"}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	lostCheckEvery = 50 * time.Millisecond
	defer func() { lostCheckEvery = 5 * time.Second }()
	var buf bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- watchJob(st, rec, 10, &buf) }()
	select {
	case code := <-done:
		if code != 1 || !strings.Contains(buf.String(), "FAILED (exit 254)") {
			t.Fatalf("code %d out %q", code, buf.String())
		}
		if !st.IsSeen(rec.ID) {
			t.Error("not marked seen")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watchJob hung on a terminal job without events")
	}
}

func TestDefaultWatchEvery(t *testing.T) {
	if got := defaultWatchEveryFor(true); got != 10 {
		t.Errorf("terminal: %d, want 10", got)
	}
	if got := defaultWatchEveryFor(false); got != 25 {
		t.Errorf("not a terminal: %d, want 25", got)
	}
}

// The demo never alerts: "nothing leaves your machine" holds for it
// even when the user has set up alerts.
func TestDemoRunsQuiet(t *testing.T) {
	args := demoRunArgs("/bin/fernsicht")
	found := false
	for _, a := range args {
		if a == "--" {
			break
		}
		if a == "--no-notify" {
			found = true
		}
	}
	if !found {
		t.Fatalf("demo run args %q lack --no-notify", args)
	}
}

// The demo never messages a Codex session either.
func TestDemoNeverWakes(t *testing.T) {
	for _, a := range demoRunArgs("/bin/fernsicht") {
		if a == "--" {
			break
		}
		if a == "--no-wake" {
			return
		}
	}
	t.Fatal("demo run args lack --no-wake")
}
