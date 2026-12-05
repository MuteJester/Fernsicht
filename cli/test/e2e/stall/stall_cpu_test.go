//go:build unix

package stall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

// A job that prints nothing but keeps a CPU busy is not stalled: no
// stall alert, no stall event.
func TestBusySilentJobIsNotStalled(t *testing.T) {
	s := NewNtfy(t)
	conf := NtfyConfig(t, s, `min_duration = "1h"`)
	dir := JobsDir(t)
	// One busy process, no children: macOS cannot see reaped children.
	busy := `$| = 1; print "x\n"; my $t = time + 4; 1 while time < $t;`
	_, errOut, code := RunIn(t, dir, "run", "--config", conf, "--stall-after", "1s", "--name", "busy", "--", "perl", "-e", busy)
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	if got := s.Got(); len(got) != 0 {
		t.Errorf("published %+v for a busy job", got)
	}
	ev, err := os.ReadFile(filepath.Join(dir, "jobs", "1", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ev), `"stall"`) {
		t.Errorf("busy job got a stall event:\n%s", ev)
	}
}
