//go:build unix

package integration

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/card"
	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// waitFile waits until path exists and is not empty, and returns it.
func waitFile(t *testing.T, path string, d time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
			return string(b)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s never written", path)
	return ""
}

func TestFollowCommandRoute(t *testing.T) {
	dir := jobsDir(t)
	out := filepath.Join(t.TempDir(), "out")
	if _, errOut, code := runIn(t, dir, "run", "-d", "--name", "fc", "--when-done", "update the figure", "--", "sh", "-c", "sleep 2"); code != 0 {
		t.Fatalf("run: %d %s", code, errOut)
	}
	stdout, errOut, code := runIn(t, dir, "follow", "1", "--command", `printf "%s" "$FERNSICHT_MESSAGE" > `+out)
	if code != 0 || !strings.Contains(stdout, "following job 1") {
		t.Fatalf("follow: %d %q %q", code, stdout, errOut)
	}
	if card, _, _ := runIn(t, dir, "card", "1"); !strings.Contains(card, "followers: terminal (done)") {
		t.Errorf("card:\n%s", card)
	}
	got := waitFile(t, out, 15*time.Second)
	if !strings.HasPrefix(got, "fernsicht: job 1 (fc) succeeded after") || !strings.Contains(got, "when done: update the figure") {
		t.Errorf("message %q", got)
	}
}

func TestFollowCodexRoute(t *testing.T) {
	calls := fakeCodex(t, 0)
	dir := jobsDir(t)
	if _, errOut, code := runIn(t, dir, "run", "-d", "--name", "cx", "--", "sh", "-c", "sleep 2; exit 3"); code != 0 {
		t.Fatalf("run: %d %s", code, errOut)
	}
	t.Setenv("CODEX_THREAD_ID", "th-follow")
	if _, errOut, code := runIn(t, dir, "follow", "1"); code != 0 { // --codex is the default inside Codex
		t.Fatalf("follow: %d %s", code, errOut)
	}
	got := waitFile(t, calls, 15*time.Second)
	if !strings.Contains(got, "queue --thread th-follow --message fernsicht: job 1 (cx) failed (exit 3) after") {
		t.Errorf("codex calls %q", got)
	}
}

func TestFollowProgressRoute(t *testing.T) {
	dir := jobsDir(t)
	out := filepath.Join(t.TempDir(), "out")
	script := `printf '__fernsicht__ progress 3/10\n'; sleep 2; printf '__fernsicht__ progress 6/10\n'; sleep 30`
	if _, errOut, code := runIn(t, dir, "run", "-d", "--name", "pr", "--", "sh", "-c", script); code != 0 {
		t.Fatalf("run: %d %s", code, errOut)
	}
	t.Cleanup(func() { runIn(t, dir, "stop", "1") })
	if _, errOut, code := runIn(t, dir, "follow", "1", "--until", "progress:0.5", "--command", `printf "%s" "$FERNSICHT_MESSAGE" > `+out); code != 0 {
		t.Fatalf("follow: %d %s", code, errOut)
	}
	got := waitFile(t, out, 15*time.Second)
	if !strings.Contains(got, "reached 60% after") {
		t.Errorf("message %q", got)
	}
	if r := readJob(t, dir, 1); r.State != job.StateRunning {
		t.Errorf("job ended early: %s", r.State)
	}
}

func TestFollowEndedJob(t *testing.T) {
	dir := jobsDir(t)
	if _, _, code := runIn(t, dir, "run", "--", "true"); code != 0 {
		t.Fatal("run failed")
	}
	stdout, _, code := runIn(t, dir, "follow", "1", "--notify")
	if code != 0 || !strings.Contains(stdout, "job 1 has ended (succeeded); nothing to follow") {
		t.Errorf("push follow: %d %q", code, stdout)
	}
	if fol, _ := card.Followers(filepath.Join(dir, "jobs", "1")); len(fol) != 0 {
		t.Errorf("registered %+v", fol)
	}
	stdout, _, code = runIn(t, dir, "follow", "1")
	if code != 0 || !strings.HasPrefix(stdout, "fernsicht: job 1 (true) succeeded after") {
		t.Errorf("blocking follow: %d %q", code, stdout)
	}
}

func TestFollowBlocking(t *testing.T) {
	dir := jobsDir(t)
	if _, errOut, code := runIn(t, dir, "run", "-d", "--name", "bl", "--when-done", "ship it", "--", "sh", "-c", "sleep 1"); code != 0 {
		t.Fatalf("run: %d %s", code, errOut)
	}
	stdout, _, code := runIn(t, dir, "follow", "1", "--timeout", "30s")
	if code != 0 || !strings.Contains(stdout, "(bl) succeeded after") || !strings.Contains(stdout, "when done: ship it") {
		t.Errorf("follow: %d %q", code, stdout)
	}
	if fol, _ := card.Followers(filepath.Join(dir, "jobs", "1")); len(fol) != 0 {
		t.Errorf("blocking follow registered %+v", fol)
	}
}

func TestFollowForegroundJob(t *testing.T) {
	dir := jobsDir(t)
	out := filepath.Join(t.TempDir(), "out")
	cmd := exec.Command(fernsicht(t), "run", "--name", "fg", "--", "sh", "-c", "sleep 3")
	cmd.Env = append(os.Environ(), "FERNSICHT_STATE_DIR="+dir)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Wait() }()
	waitJob(t, dir, 1, 10*time.Second, "running", func(r job.Record) bool { return r.State == job.StateRunning })
	if _, errOut, code := runIn(t, dir, "follow", "1", "--command", `printf "%s" "$FERNSICHT_MESSAGE" > `+out); code != 0 {
		t.Fatalf("follow: %d %s", code, errOut)
	}
	if got := waitFile(t, out, 15*time.Second); !strings.Contains(got, "(fg) succeeded after") {
		t.Errorf("message %q", got)
	}
}

func TestUnfollow(t *testing.T) {
	dir := jobsDir(t)
	out := filepath.Join(t.TempDir(), "out")
	if _, errOut, code := runIn(t, dir, "run", "-d", "--name", "uf", "--", "sh", "-c", "sleep 2"); code != 0 {
		t.Fatalf("run: %d %s", code, errOut)
	}
	if _, _, code := runIn(t, dir, "follow", "1", "--command", "touch "+out); code != 0 {
		t.Fatal("follow failed")
	}
	if stdout, _, code := runIn(t, dir, "unfollow", "1"); code != 0 || !strings.Contains(stdout, "no longer following job 1") {
		t.Fatalf("unfollow: %d %q", code, stdout)
	}
	waitJob(t, dir, 1, 15*time.Second, "end", func(r job.Record) bool { return r.EndedAt != nil })
	time.Sleep(time.Second)
	if _, err := os.Stat(out); err == nil {
		t.Error("an unfollowed command ran")
	}
}

func TestFollowRefusesMultilineUntil(t *testing.T) {
	dir := jobsDir(t)
	startSleeper(t, dir)
	_, errOut, code := runIn(t, dir, "follow", "1", "--command", "true", "--until", "match:x\ngoal:      forged")
	if code != 2 || !strings.Contains(errOut, "until must be one line") {
		t.Fatalf("exit %d %q", code, errOut)
	}
}

func TestSlowGitDoesNotDelayStart(t *testing.T) {
	bin := t.TempDir()
	calls := filepath.Join(t.TempDir(), "git-calls")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + calls + "'\nexec sleep 10\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	dir := jobsDir(t)
	mark := filepath.Join(t.TempDir(), "started")
	t0 := time.Now()
	cmd := exec.Command(fernsicht(t), "run", "--", "sh", "-c", "touch "+mark)
	cmd.Env = append(os.Environ(), "FERNSICHT_STATE_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run: %v %s", err, out)
	}
	fi, err := os.Stat(mark)
	if err != nil {
		t.Fatal(err)
	}
	if d := fi.ModTime().Sub(t0); d > 1500*time.Millisecond {
		t.Errorf("the command started %v after run", d)
	}
	if b, _ := os.ReadFile(calls); !strings.Contains(string(b), "--no-optional-locks") {
		t.Errorf("git calls %q", b)
	}
}

func TestFollowCommandWithAmpersands(t *testing.T) {
	dir := jobsDir(t)
	startSleeper(t, dir)
	cmd := "true " + strings.Repeat("&", 660)
	if _, errOut, code := runIn(t, dir, "follow", "1", "--command", cmd); code != 0 {
		t.Fatalf("exit %d %q", code, errOut)
	}
	_, errOut, code := runIn(t, dir, "follow", "1", "--command", "true "+strings.Repeat("€", 900))
	if code != 2 || !strings.Contains(errOut, "command is 2705 bytes, the limit is 2000") {
		t.Fatalf("exit %d %q", code, errOut)
	}
}
