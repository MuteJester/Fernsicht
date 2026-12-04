//go:build unix

package integration

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// fakeCodex puts a `codex` first on PATH that appends its arguments,
// one call per line, to the returned file (after sleeping sleepSec).
func fakeCodex(t *testing.T, sleepSec int) string {
	t.Helper()
	bin := t.TempDir()
	calls := filepath.Join(t.TempDir(), "calls")
	// exec: a kill on timeout reaches the sleep itself, leaving no orphan.
	script := "#!/bin/sh\n[ " + strconv.Itoa(sleepSec) + " -gt 0 ] && exec sleep " + strconv.Itoa(sleepSec) + "\nprintf '%s\\n' \"$*\" >> '" + calls + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls
}

// supervisorGone waits until job id's supervisor process has exited.
func supervisorGone(t *testing.T, dir string, id int, d time.Duration) bool {
	t.Helper()
	pid := readJob(t, dir, id).SupervisorPID
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if pid <= 0 || syscall.Kill(pid, 0) != nil {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func readCalls(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

func ended(r job.Record) bool { return r.EndedAt != nil }

func TestWakeCodexOnEnd(t *testing.T) {
	calls := fakeCodex(t, 0)
	t.Setenv("CODEX_THREAD_ID", "t1")
	dir := jobsDir(t)
	if _, errOut, code := runIn(t, dir, "run", "-d", "--name", "w", "--", "sh", "-c", "sleep 2; exit 3"); code != 0 {
		t.Fatalf("run -d exit %d: %s", code, errOut)
	}
	waitJob(t, dir, 1, 10*time.Second, "end", ended)
	if !supervisorGone(t, dir, 1, 10*time.Second) {
		t.Fatal("supervisor still running")
	}
	got := readCalls(t, calls)
	want := `queue --thread t1 --message fernsicht: job 1 (w) failed (exit 3) after `
	if len(got) != 1 || !strings.HasPrefix(got[0], want) {
		t.Fatalf("codex calls = %q, want one starting %q", got, want)
	}
}

func TestNoWakeWithoutCodexOrWithFlag(t *testing.T) {
	cases := []struct {
		name   string
		thread string
		args   []string
	}{
		{"no-wake flag", "t1", []string{"run", "-d", "--no-wake", "--", "true"}},
		{"outside codex", "", []string{"run", "-d", "--", "true"}},
		{"foreground", "t1", []string{"run", "--", "true"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			calls := fakeCodex(t, 0)
			t.Setenv("CODEX_THREAD_ID", c.thread)
			dir := jobsDir(t)
			if _, errOut, code := runIn(t, dir, c.args...); code != 0 {
				t.Fatalf("exit %d: %s", code, errOut)
			}
			waitJob(t, dir, 1, 10*time.Second, "end", ended)
			if !supervisorGone(t, dir, 1, 10*time.Second) {
				t.Fatal("supervisor still running")
			}
			if got := readCalls(t, calls); got != nil {
				t.Errorf("codex called: %q", got)
			}
		})
	}
}

func TestWakeCodexOnStallThenEnd(t *testing.T) {
	calls := fakeCodex(t, 0)
	t.Setenv("CODEX_THREAD_ID", "t2")
	dir := jobsDir(t)
	if _, errOut, code := runIn(t, dir, "run", "-d", "--stall-after", "1s", "--", "sh", "-c", "echo x; sleep 4"); code != 0 {
		t.Fatalf("run -d exit %d: %s", code, errOut)
	}
	waitJob(t, dir, 1, 15*time.Second, "end", ended)
	if !supervisorGone(t, dir, 1, 10*time.Second) {
		t.Fatal("supervisor still running")
	}
	got := readCalls(t, calls)
	if len(got) != 2 || !strings.Contains(got[0], "looks stalled") || !strings.Contains(got[1], "succeeded after") {
		t.Fatalf("codex calls = %q, want a stall then the end", got)
	}
}

// A hung codex never holds the job record, and the supervisor gives up
// on it after its timeout.
func TestWakeCodexHangIsBounded(t *testing.T) {
	fakeCodex(t, 60)
	t.Setenv("CODEX_THREAD_ID", "t3")
	dir := jobsDir(t)
	if _, errOut, code := runIn(t, dir, "run", "-d", "--", "true"); code != 0 {
		t.Fatalf("run -d exit %d: %s", code, errOut)
	}
	waitJob(t, dir, 1, 5*time.Second, "end", ended)
	if !supervisorGone(t, dir, 1, 25*time.Second) {
		t.Fatal("supervisor still running 25s after the job ended")
	}
}
