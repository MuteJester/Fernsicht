package jobs

import (
	"strings"
	"testing"
	"time"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestWaitAnyReturnsOnTheFirstJob(t *testing.T) {
	dir := JobsDir(t)
	for _, args := range [][]string{{"--name", "quick", "--", "sleep", "0.5"}, {"--name", "slow", "--", "sleep", "60"}} {
		if _, errOut, code := RunIn(t, dir, append([]string{"run", "-d"}, args...)...); code != 0 {
			t.Fatalf("run -d: %s", errOut)
		}
	}
	t.Cleanup(func() { RunIn(t, dir, "stop", "2") })
	start := time.Now()
	out, errOut, code := RunIn(t, dir, "wait", "1", "2", "--any", "--timeout", "30s")
	if code != 0 || time.Since(start) > 20*time.Second {
		t.Fatalf("wait --any exit %d after %v: %q %q", code, time.Since(start), out, errOut)
	}
	if !strings.Contains(out, "quick") || strings.Contains(out, "slow") && !strings.Contains(out, "running") {
		t.Errorf("wait --any output %q", out)
	}
}
