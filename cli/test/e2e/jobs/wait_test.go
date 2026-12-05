package jobs

import (
	"strings"
	"testing"
	"time"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestWaitCLIMatchAndExitCodes(t *testing.T) {
	dir := JobsDir(t)
	if _, e, code := RunIn(t, dir, "run", "-d", "--", "sh", "-c", "sleep 1; echo READY; sleep 30"); code != 0 {
		t.Fatalf("run -d: %d %s", code, e)
	}
	start := time.Now()
	out, e, code := RunIn(t, dir, "wait", "1", "--until", "match:READY")
	if code != 5 || time.Since(start) > 5*time.Second {
		t.Fatalf("exit %d after %v\n%s%s", code, time.Since(start), out, e)
	}
	if _, _, code := RunIn(t, dir, "stop", "1"); code != 0 {
		t.Fatalf("stop %d", code)
	}
}

func TestWaitCLIStalledJob(t *testing.T) {
	dir := JobsDir(t)
	if _, e, code := RunIn(t, dir, "run", "-d", "--stall-after", "2s", "--", "sh", "-c",
		`for i in 1 2 3; do echo "__fernsicht__ progress $i/10"; sleep 0.1; done; sleep 30`); code != 0 {
		t.Fatalf("run -d: %d %s", code, e)
	}
	start := time.Now()
	out, e, code := RunIn(t, dir, "wait", "1")
	if code != 3 || time.Since(start) > 6*time.Second {
		t.Fatalf("exit %d after %v\n%s%s", code, time.Since(start), out, e)
	}
	if hint := "hint: fernsicht wait 1 --until done keeps waiting through stalls"; !strings.Contains(out, hint) {
		t.Errorf("default-condition stall: stdout missing %q:\n%s", hint, out)
	}
	// Asked for stalls explicitly: no hint.
	if out, _, code := RunIn(t, dir, "wait", "1", "--until", "stalled"); code != 3 || strings.Contains(out, "hint:") {
		t.Errorf("--until stalled: exit %d\n%s", code, out)
	}
}

func TestWaitCLIUnknown(t *testing.T) {
	dir := JobsDir(t)
	_, e, code := RunIn(t, dir, "wait", "99")
	if code != 64 || !strings.Contains(e, `no job "99"`) {
		t.Fatalf("exit %d %q", code, e)
	}
	if _, _, code := RunIn(t, dir, "wait", "1", "--until", "bogus"); code != 64 {
		t.Fatalf("bad until exit %d", code)
	}
}

func TestWaitCLIFailAfter95(t *testing.T) {
	dir := JobsDir(t)
	if _, e, code := RunIn(t, dir, "run", "-d", "--", "sh", "-c",
		`echo "__fernsicht__ progress 95/100"; sleep 1; exit 1`); code != 0 {
		t.Fatalf("run -d: %d %s", code, e)
	}
	out, e, code := RunIn(t, dir, "wait", "1")
	if code != 1 || !strings.Contains(out, "FAILED (exit 1)") || !strings.Contains(out, "at 95%") {
		t.Fatalf("exit %d\n%s%s", code, out, e)
	}
}

func TestWaitCLITimeoutAndFinished(t *testing.T) {
	dir := JobsDir(t)
	if _, e, code := RunIn(t, dir, "run", "-d", "--", "sleep", "30"); code != 0 {
		t.Fatalf("run -d: %d %s", code, e)
	}
	out, _, code := RunIn(t, dir, "wait", "1", "--timeout", "1s", "--json")
	if code != 4 || !strings.Contains(out, `"code": 4`) {
		t.Fatalf("exit %d\n%s", code, out)
	}
	out, _, code = RunIn(t, dir, "wait", "last", "--timeout", "1s")
	if code != 4 || !strings.Contains(out, "still running after 1s:") {
		t.Fatalf("exit %d\n%s", code, out)
	}
	RunIn(t, dir, "stop", "1")
	if _, _, code := RunIn(t, dir, "wait", "1"); code != 2 {
		t.Fatalf("finished (canceled) exit %d", code)
	}
}

func TestWaitTimeoutOneLine(t *testing.T) {
	dir := JobsDir(t)
	if _, e, code := RunIn(t, dir, "run", "-d", "--", "sleep", "30"); code != 0 {
		t.Fatalf("run -d: %d %s", code, e)
	}
	defer RunIn(t, dir, "stop", "1")
	out, _, code := RunIn(t, dir, "wait", "1", "--timeout", "1s")
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if code != 4 || len(lines) != 1 || !strings.HasPrefix(lines[0], `still running after 1s: job 1 "`) {
		t.Fatalf("exit %d, want one line:\n%s", code, out)
	}
}

func TestWaitTimeoutFinishedJobNotStillRunning(t *testing.T) {
	dir := JobsDir(t)
	RunIn(t, dir, "run", "--name", "fast", "--", "true")
	if _, e, code := RunIn(t, dir, "run", "-d", "--name", "slow", "--", "sleep", "30"); code != 0 {
		t.Fatalf("run -d: %d %s", code, e)
	}
	defer RunIn(t, dir, "stop", "slow")
	out, _, code := RunIn(t, dir, "wait", "fast", "slow", "--all", "--timeout", "1s")
	if code != 4 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	for _, l := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if strings.Contains(l, `"fast"`) && strings.HasPrefix(l, "still running") {
			t.Errorf("finished job reported as still running: %q", l)
		}
		if strings.Contains(l, `"slow"`) && !strings.HasPrefix(l, "still running after 1s: ") {
			t.Errorf("running job line: %q", l)
		}
	}
}
