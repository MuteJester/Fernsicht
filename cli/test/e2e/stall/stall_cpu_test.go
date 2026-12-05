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

// A job that keeps a CPU busy and prints nothing past [jobs]
// busy_silent_after gets one BUSY, SILENT warning: an event, one alert,
// a watch line, and it is still not stalled.
func TestBusySilentWarningOnce(t *testing.T) {
	s := NewNtfy(t)
	conf := NtfyConfig(t, s, `min_duration = "1h"`+"\n[jobs]\n"+`busy_silent_after = "2s"`)
	dir := JobsDir(t)
	busy := `$| = 1; print "x\n"; my $t = time + 6; 1 while time < $t;`
	_, errOut, code := RunIn(t, dir, "run", "--config", conf, "--stall-after", "1s", "--name", "spin", "--", "perl", "-e", busy)
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	got := s.Got()
	if len(got) != 1 || got[0].Title != "fernsicht: spin BUSY, SILENT" || !strings.Contains(got[0].Body, "keeps a CPU busy") {
		t.Fatalf("published %+v, want one BUSY, SILENT alert", got)
	}
	ev, _ := os.ReadFile(filepath.Join(dir, "jobs", "1", "events.jsonl"))
	if strings.Count(string(ev), `"busy_silent"`) != 1 || strings.Contains(string(ev), `"stall"`) {
		t.Errorf("events:\n%s", ev)
	}
	out, _, _ := RunIn(t, dir, "watch", "1")
	if !strings.Contains(out, "BUSY, SILENT · no output for") {
		t.Errorf("watch:\n%s", out)
	}
}

func TestBusySilentAfterInvalid(t *testing.T) {
	dir := JobsDir(t)
	conf := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(conf, []byte("[jobs]\nbusy_silent_after = \"soon\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, errOut, code := RunIn(t, dir, "run", "--config", conf, "--", "true")
	if code != 2 || !strings.Contains(errOut, "busy_silent_after") {
		t.Errorf("exit %d %q", code, errOut)
	}
}
