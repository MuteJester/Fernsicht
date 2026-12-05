//go:build unix

package alerts

import (
	"strings"
	"testing"
	"time"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestWakeCodexOnEnd(t *testing.T) {
	calls := FakeCodex(t, 0)
	t.Setenv("CODEX_THREAD_ID", "t1")
	dir := JobsDir(t)
	if _, errOut, code := RunIn(t, dir, "run", "-d", "--name", "w", "--", "sh", "-c", "sleep 2; exit 3"); code != 0 {
		t.Fatalf("run -d exit %d: %s", code, errOut)
	}
	WaitJob(t, dir, 1, 10*time.Second, "end", Ended)
	if !SupervisorGone(t, dir, 1, 10*time.Second) {
		t.Fatal("supervisor still running")
	}
	got := ReadCalls(t, calls)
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
			calls := FakeCodex(t, 0)
			t.Setenv("CODEX_THREAD_ID", c.thread)
			dir := JobsDir(t)
			if _, errOut, code := RunIn(t, dir, c.args...); code != 0 {
				t.Fatalf("exit %d: %s", code, errOut)
			}
			WaitJob(t, dir, 1, 10*time.Second, "end", Ended)
			if !SupervisorGone(t, dir, 1, 10*time.Second) {
				t.Fatal("supervisor still running")
			}
			if got := ReadCalls(t, calls); got != nil {
				t.Errorf("codex called: %q", got)
			}
		})
	}
}

func TestWakeCodexOnStallThenEnd(t *testing.T) {
	calls := FakeCodex(t, 0)
	t.Setenv("CODEX_THREAD_ID", "t2")
	dir := JobsDir(t)
	if _, errOut, code := RunIn(t, dir, "run", "-d", "--stall-after", "1s", "--", "sh", "-c", "echo x; sleep 4"); code != 0 {
		t.Fatalf("run -d exit %d: %s", code, errOut)
	}
	WaitJob(t, dir, 1, 15*time.Second, "end", Ended)
	if !SupervisorGone(t, dir, 1, 10*time.Second) {
		t.Fatal("supervisor still running")
	}
	got := ReadCalls(t, calls)
	if len(got) != 2 || !strings.Contains(got[0], "looks stalled") || !strings.Contains(got[1], "succeeded after") {
		t.Fatalf("codex calls = %q, want a stall then the end", got)
	}
}

// A hung codex never holds the job record, and the supervisor gives up
// on it after its timeout.
func TestWakeCodexHangIsBounded(t *testing.T) {
	FakeCodex(t, 60)
	t.Setenv("CODEX_THREAD_ID", "t3")
	dir := JobsDir(t)
	if _, errOut, code := RunIn(t, dir, "run", "-d", "--", "true"); code != 0 {
		t.Fatalf("run -d exit %d: %s", code, errOut)
	}
	WaitJob(t, dir, 1, 5*time.Second, "end", Ended)
	if !SupervisorGone(t, dir, 1, 25*time.Second) {
		t.Fatal("supervisor still running 25s after the job ended")
	}
}
