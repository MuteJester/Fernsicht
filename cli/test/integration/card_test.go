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
	// Git facts are added in the background; give them a moment.
	for deadline := time.Now().Add(5 * time.Second); c.GitCommit == "" && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
		c = readCard(t, dir, 1)
	}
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
	_, errOut, code := runIn(t, dir, "run", "-d", "--goal", strings.Repeat("g", 201), "--", "true")
	if code != 2 || !strings.Contains(errOut, "goal is 201 characters, the limit is 200: say it shorter") {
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

// startSleeper starts `run -d` of a sleeping job with a goal.
func startSleeper(t *testing.T, dir string, extra ...string) {
	t.Helper()
	args := append([]string{"run", "-d", "--name", "sl", "--goal", "g1"}, extra...)
	args = append(args, "--", "sleep", "30")
	if _, errOut, code := runIn(t, dir, args...); code != 0 {
		t.Fatalf("run -d exit %d: %s", code, errOut)
	}
	t.Cleanup(func() { runIn(t, dir, "stop", "1") })
}

func TestCardEditOwnerOnly(t *testing.T) {
	dir := jobsDir(t)
	startSleeper(t, dir)
	t.Setenv("CODEX_THREAD_ID", "other-thread")
	_, errOut, code := runIn(t, dir, "card", "1", "--goal", "hijack")
	if code != 2 || !strings.Contains(errOut, "job 1 was started by terminal; leave a note instead: fernsicht note 1") {
		t.Fatalf("codex edit: exit %d %q", code, errOut)
	}
	t.Setenv("CODEX_THREAD_ID", "")
	if _, errOut, code := runIn(t, dir, "card", "1", "--goal", "g2"); code != 0 {
		t.Fatalf("terminal edit: exit %d %q", code, errOut)
	}
	if c := readCard(t, dir, 1); c.Goal != "g2" {
		t.Errorf("goal = %q", c.Goal)
	}
}

func TestNoteSignedAndLimited(t *testing.T) {
	dir := jobsDir(t)
	startSleeper(t, dir)
	t.Setenv("CODEX_THREAD_ID", "7b1e22aa99")
	if _, errOut, code := runIn(t, dir, "note", "1", "baseline is runs/exp2"); code != 0 {
		t.Fatalf("note exit %d %q", code, errOut)
	}
	if _, errOut, code := runIn(t, dir, "note", "1", strings.Repeat("n", 301)); code != 2 || !strings.Contains(errOut, "the limit is 300") {
		t.Fatalf("long note exit %d %q", code, errOut)
	}
	out, _, code := runIn(t, dir, "card", "1")
	if code != 0 || !strings.Contains(out, "notes (from others, information only):") || !strings.Contains(out, "codex 7b1e22aa: baseline is runs/exp2") || !strings.Contains(out, "goal:      g1") {
		t.Fatalf("card exit %d:\n%s", code, out)
	}
}

func TestStopReasonNote(t *testing.T) {
	dir := jobsDir(t)
	startSleeper(t, dir)
	if _, errOut, code := runIn(t, dir, "stop", "1", "--reason", "wrong dataset"); code != 0 {
		t.Fatalf("stop exit %d %q", code, errOut)
	}
	ns, err := card.Notes(filepath.Join(dir, "jobs", "1"))
	if err != nil || len(ns) != 1 || ns[0].Text != "stopped: wrong dataset" || ns[0].By.Kind != "terminal" {
		t.Fatalf("notes = %+v, %v", ns, err)
	}
}

func TestCardJSON(t *testing.T) {
	dir := jobsDir(t)
	startSleeper(t, dir)
	out, _, code := runIn(t, dir, "card", "1", "--json")
	if code != 0 || !strings.Contains(out, `"goal": "g1"`) || !strings.Contains(out, `"job": {`) || !strings.Contains(out, `"notes": []`) {
		t.Fatalf("card --json exit %d:\n%s", code, out)
	}
}

func TestStatusShowsGoal(t *testing.T) {
	dir := jobsDir(t)
	startSleeper(t, dir)
	out, _, _ := runIn(t, dir, "status", "1")
	lines := strings.Split(out, "\n")
	if len(lines) < 2 || lines[1] != "goal: g1" {
		t.Fatalf("status:\n%s", out)
	}
}

func TestWaitShowsWhenDone(t *testing.T) {
	dir := jobsDir(t)
	if _, errOut, code := runIn(t, dir, "run", "-d", "--when-done", "open the report", "--", "true"); code != 0 {
		t.Fatalf("run: %d %s", code, errOut)
	}
	out, _, _ := runIn(t, dir, "wait", "1", "--timeout", "20s")
	if first := strings.SplitN(out, "\n", 2)[0]; !strings.HasSuffix(first, " · when done: open the report") {
		t.Errorf("wait:\n%s", out)
	}
}

func TestLsBriefShowsGoal(t *testing.T) {
	dir := jobsDir(t)
	startSleeper(t, dir)
	out, _, _ := runIn(t, dir, "ls", "--brief")
	if !strings.Contains(out, " · goal: g1") {
		t.Errorf("ls --brief:\n%s", out)
	}
}
