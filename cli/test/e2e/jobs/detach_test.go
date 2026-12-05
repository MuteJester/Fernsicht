package jobs

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

// TestWindowsDetachAndWait uses no shell tools, so it runs on every
// platform (the cli-windows CI job selects it with -run Windows).
func TestWindowsDetachAndWait(t *testing.T) {
	bin := Fernsicht(t)
	env := append(os.Environ(),
		"FERNSICHT_STATE_DIR="+t.TempDir(),
		"FERNSICHT_DEMO_STEPS=3", "FERNSICHT_DEMO_INTERVAL_MS=50")
	cmd := exec.Command(bin, "run", "-d", "--", bin, "__demo-worker")
	cmd.Env = env
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run -d: %v\n%s", err, out)
	}
	w := exec.Command(bin, "wait", "1")
	w.Env = env
	out, err := w.CombinedOutput()
	if err != nil {
		t.Fatalf("wait 1: %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "succeeded") {
		t.Errorf("wait output lacks succeeded: %s", out)
	}
}
