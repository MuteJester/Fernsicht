package jobs

import (
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestWatchMilestones(t *testing.T) {
	dir := JobsDir(t)
	if _, e, code := RunIn(t, dir, "run", "-d", "--", "sh", "-c",
		`for i in $(seq 1 20); do echo "__fernsicht__ progress $i/20"; sleep 0.05; done; echo "ValueError: boom"; exit 1`); code != 0 {
		t.Fatalf("run -d: %d %s", code, e)
	}
	out, e, code := RunIn(t, dir, "watch", "1", "--every", "10")
	if code != 1 {
		t.Fatalf("exit %d\n%s%s", code, out, e)
	}
	if strings.Contains(out, "\x1b") {
		t.Fatalf("ANSI in non-TTY output: %q", out)
	}
	pos := 0
	for _, want := range []string{"started", "10%", "20%", "30%", "40%", "50%", "60%", "70%", "80%", "90%", "100%", "error L", "ValueError: boom", "FAILED (exit 1)"} {
		i := strings.Index(out[pos:], want)
		if i < 0 {
			t.Fatalf("missing %q in order\n%s", want, out)
		}
		pos += i + len(want)
	}
	if n := strings.Count(out, "% ("); n != 10 {
		t.Fatalf("want 10 progress lines, got %d\n%s", n, out)
	}
	if _, _, code := RunIn(t, dir, "status", "1"); code != 0 && code != 1 {
		t.Fatalf("status %d", code)
	}
}

func TestWatchUnknownAndFinished(t *testing.T) {
	dir := JobsDir(t)
	if _, _, code := RunIn(t, dir, "watch", "99"); code != 64 {
		t.Fatalf("unknown exit %d", code)
	}
	if _, _, code := RunIn(t, dir, "watch"); code != 64 {
		t.Fatalf("usage exit %d", code)
	}
	RunIn(t, dir, "run", "-d", "--", "true")
	out, _, code := RunIn(t, dir, "watch", "last")
	if code != 0 || !strings.Contains(out, "succeeded") {
		t.Fatalf("exit %d\n%s", code, out)
	}
}

// Off a terminal (an agent's monitor) the default step is 25%.
func TestWatchDefaultStepOffTerminal(t *testing.T) {
	dir := JobsDir(t)
	if _, e, code := RunIn(t, dir, "run", "-d", "--", "sh", "-c",
		`for i in $(seq 1 20); do echo "__fernsicht__ progress $i/20"; sleep 0.02; done`); code != 0 {
		t.Fatalf("run -d: %d %s", code, e)
	}
	out, _, _ := RunIn(t, dir, "watch", "1")
	if strings.Contains(out, "10% ") || !strings.Contains(out, "25% (5/20)") {
		t.Fatalf("want 25%% steps off a terminal:\n%s", out)
	}
}
