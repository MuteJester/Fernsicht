package cards

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

// The [cards] limits in a config file bound what run, card and note
// accept, and how many notes the card shows.
func TestCardLimitsFromConfig(t *testing.T) {
	dir := JobsDir(t)
	conf := filepath.Join(t.TempDir(), "c.toml")
	body := "[cards]\ngoal = 10\nexpect = 11\nwhen_done = 12\nnote = 13\nnotes_shown = 1\nmax_notes = 2\n"
	if err := os.WriteFile(conf, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ flag, ok, long, key string }{
		{"--goal", "short goal", "a goal of eleven", "goal"},
		{"--expect", "short exp", "an expect of twelve", "expect"},
		{"--when-done", "short when", "a when-done of thirteen", "when-done"},
	} {
		_, errOut, code := RunIn(t, dir, "run", "-d", "--config", conf, c.flag, c.long, "--", "true")
		if code != 2 || !strings.Contains(errOut, c.key) {
			t.Errorf("%s over the limit: exit %d stderr %q", c.flag, code, errOut)
		}
	}
	StartSleeper(t, dir, "--config", conf)
	if _, errOut, code := RunIn(t, dir, "card", "1", "--config", conf, "--expect", "fits ok"); code != 0 {
		t.Errorf("card --expect within limit: exit %d %q", code, errOut)
	}
	if _, errOut, code := RunIn(t, dir, "note", "1", "--config", conf, "fourteen chars"); code != 2 || !strings.Contains(errOut, "note") {
		t.Errorf("long note: exit %d %q", code, errOut)
	}
	for _, n := range []string{"first", "second"} {
		if _, errOut, code := RunIn(t, dir, "note", "1", "--config", conf, n); code != 0 {
			t.Fatalf("note %s: exit %d %q", n, code, errOut)
		}
	}
	if _, errOut, code := RunIn(t, dir, "note", "1", "--config", conf, "third"); code == 0 || !strings.Contains(errOut, "max_notes") {
		t.Errorf("third note: exit %d %q", code, errOut)
	}
	out, _, _ := RunIn(t, dir, "card", "1", "--config", conf)
	if !strings.Contains(out, "second") || strings.Contains(out, "first") {
		t.Errorf("card shows other than the newest 1 note: %q", out)
	}
}
