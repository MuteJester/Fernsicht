package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/card"
	"github.com/MuteJester/fernsicht/cli/internal/job"
)

func readCard(t *testing.T, dir string, id int) card.Card {
	t.Helper()
	c, err := card.Read(filepath.Join(dir, "jobs", itoaID(id)))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func itoaID(id int) string { return strconv.Itoa(id) }

func TestRunWritesCard(t *testing.T) {
	dir := jobsDir(t)
	repo := t.TempDir()
	if _, err := exec.LookPath("git"); err == nil {
		for _, args := range [][]string{{"init", "-q", "-b", "exp3"}, {"-c", "user.email=t@t", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "x"}} {
			cmd := exec.Command("git", args...)
			cmd.Dir = repo
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
	}
	cmd := exec.Command(fernsicht(t), "run", "-d", "--goal", "retrain on set 3", "--expect", "val loss under 0.21",
		"--when-done", "update the figure", "--", "true")
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "FERNSICHT_STATE_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run -d: %v %s", err, out)
	}
	waitJob(t, dir, 1, 10*time.Second, "end", func(r job.Record) bool { return r.EndedAt != nil })
	c := readCard(t, dir, 1)
	if c.Goal != "retrain on set 3" || c.Expect != "val loss under 0.21" || c.WhenDone != "update the figure" {
		t.Errorf("intent = %+v", c.Intent)
	}
	if c.StartedBy.Kind != "terminal" || c.StartedAt.IsZero() {
		t.Errorf("started by %+v at %v", c.StartedBy, c.StartedAt)
	}
	if _, err := exec.LookPath("git"); err == nil && (c.GitBranch != "exp3" || len(c.GitCommit) < 7) {
		t.Errorf("git = %q %q", c.GitBranch, c.GitCommit)
	}
}

func TestRunGoalTooLong(t *testing.T) {
	dir := jobsDir(t)
	_, errOut, code := runIn(t, dir, "run", "-d", "--goal", strings.Repeat("g", 121), "--", "true")
	if code != 2 || !strings.Contains(errOut, "goal is 121 characters, the limit is 120: say it shorter") {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "jobs", "1")); err == nil {
		t.Error("a job was created")
	}
}

func TestRunCardFromClaudeEnv(t *testing.T) {
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "abcdef1234")
	dir := jobsDir(t)
	if _, errOut, code := runIn(t, dir, "run", "--", "true"); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	c := readCard(t, dir, 1)
	if c.StartedBy.Kind != "claude-code" || c.StartedBy.Session != "abcdef1234" {
		t.Errorf("started by %+v", c.StartedBy)
	}
}
