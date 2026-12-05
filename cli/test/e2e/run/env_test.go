package run

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

// The wrapped command learns it is supervised through FERNSICHT_JOB,
// which the Python SDK checks before emitting __fernsicht__ lines.

func TestFernsichtJobEnvForeground(t *testing.T) {
	dir := JobsDir(t)
	out, errOut, code := RunIn(t, dir, "run", "--", "sh", "-c", `echo "JOB=$FERNSICHT_JOB"`)
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	if got := strings.TrimSpace(out); got != "JOB=1" {
		t.Fatalf("stdout %q, want JOB=1", got)
	}
}

func TestFernsichtJobEnvOverridesInherited(t *testing.T) {
	dir := JobsDir(t)
	t.Setenv("FERNSICHT_JOB", "outer")
	out, errOut, code := RunIn(t, dir, "run", "--", "sh", "-c", `env | grep -c '^FERNSICHT_JOB=' ; echo "JOB=$FERNSICHT_JOB"`)
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	if got := strings.Fields(out); len(got) != 2 || got[0] != "1" || got[1] != "JOB=1" {
		t.Fatalf("stdout %q, want one FERNSICHT_JOB entry equal to 1", out)
	}
}

func TestFernsichtJobEnvDetached(t *testing.T) {
	dir := JobsDir(t)
	_, errOut, code := RunIn(t, dir, "run", "-d", "--", "sh", "-c", `echo "JOB=$FERNSICHT_JOB"`)
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	rec := WaitJob(t, dir, 1, 10*time.Second, "terminal", func(r job.Record) bool { return r.State.Terminal() })
	b, err := os.ReadFile(rec.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "JOB=1") {
		t.Fatalf("log %q, want JOB=1 (state %q exit %+v)", b, rec.State, rec.Exit)
	}
}
