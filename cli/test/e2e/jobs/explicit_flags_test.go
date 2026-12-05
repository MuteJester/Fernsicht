package jobs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

// Every command finds the store from --state-dir and reads --config,
// not only from FERNSICHT_STATE_DIR (which the other tests set): here
// the environment points at an empty store.
func TestEveryCommandTakesStateDirAndConfig(t *testing.T) {
	store := JobsDir(t)
	empty := t.TempDir()
	conf := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(conf, []byte("[cards]\nnotes_shown = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "followed")
	if _, errOut, code := RunIn(t, empty, "run", "-d", "--state-dir", store, "--name", "flags", "--", "sh", "-c", "echo hello-flags; sleep 30"); code != 0 {
		t.Fatalf("run -d: %s", errOut)
	}
	WaitJob(t, store, 1, 10*time.Second, "output", func(r job.Record) bool { return len(r.Tail) > 0 })

	steps := []struct {
		args []string
		want string
	}{
		{[]string{"ls", "--state-dir", store, "--config", conf}, "flags"},
		{[]string{"status", "1", "--state-dir", store, "--config", conf}, "flags"},
		{[]string{"logs", "1", "--state-dir", store, "--config", conf}, "hello-flags"},
		{[]string{"note", "1", "--state-dir", store, "--config", conf, "first note"}, ""},
		{[]string{"note", "1", "--state-dir", store, "second note"}, ""},
		{[]string{"card", "1", "--state-dir", store, "--config", conf, "--when-done", "tell the team"}, ""},
		{[]string{"card", "1", "--state-dir", store, "--notes"}, "first note"},
		{[]string{"follow", "1", "--state-dir", store, "--config", conf, "--command", "echo ran > " + out}, "following job 1"},
		{[]string{"unfollow", "1", "--state-dir", store, "--config", conf}, ""},
		{[]string{"follow", "1", "--state-dir", store, "--command", "echo ran > " + out}, "following job 1"},
		{[]string{"stop", "1", "--state-dir", store, "--config", conf}, "canceled"},
		{[]string{"wait", "1", "--state-dir", store, "--config", conf, "--timeout", "20s"}, "canceled"},
		{[]string{"watch", "1", "--state-dir", store, "--config", conf}, "canceled"},
		{[]string{"doctor", "--state-dir", store, "--config", conf}, ""},
	}
	for _, s := range steps {
		got, errOut, code := RunIn(t, empty, s.args...)
		if code != 0 && s.args[0] != "wait" && s.args[0] != "watch" {
			t.Errorf("%v: exit %d %q", s.args, code, errOut)
		}
		if !strings.Contains(got+errOut, s.want) {
			t.Errorf("%v: output lacks %q: %q %q", s.args, s.want, got, errOut)
		}
	}
	if card, errOut, _ := RunIn(t, store, "card", "1", "--config", conf); !strings.Contains(card, "tell the team") || strings.Contains(card, "first note") {
		t.Errorf("card with notes_shown 1 from --config:\n%s%s", card, errOut)
	}
	WaitFile(t, out, 15*time.Second)
	if entries, _ := os.ReadDir(filepath.Join(empty, "jobs")); len(entries) != 0 {
		t.Errorf("the empty store got %d jobs", len(entries))
	}
}

func TestFollowCodexOutsideCodex(t *testing.T) {
	dir := JobsDir(t)
	StartSleeper(t, dir)
	_, errOut, code := RunIn(t, dir, "follow", "1", "--codex")
	if code != 2 || !strings.Contains(errOut, "CODEX_THREAD_ID") {
		t.Errorf("exit %d %q", code, errOut)
	}
}

func TestShortVersionFlag(t *testing.T) {
	out, _, code := Run(t, "-V")
	if code != 0 || !strings.HasPrefix(out, "fernsicht ") || !strings.Contains(out, "commit:") {
		t.Errorf("-V: exit %d %q", code, out)
	}
}
