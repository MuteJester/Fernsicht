// Integration tests: config file and custom patterns.
package run

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

// --- --pattern: custom regex from CLI ---

func TestPhase4_CustomPatternFlag(t *testing.T) {
	// Custom regex: matches lines like "step 50/100" with our own
	// shape. Two consecutive matches → confidence locks → ticks fire.
	_, errOut, code := Run(t, "run", "--no-pty", "--debug",
		"--pattern", `progress (\d+)`,
		"--",
		"bash", "-c", `
echo "starting"
echo "progress 25"
echo "progress 50"
echo "progress 75"
echo "done"
`)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errOut)
	}
	if !strings.Contains(errOut, "[parse] custom:flag-1") {
		t.Errorf("expected '[parse] custom:flag-1' lines; got: %q", errOut)
	}
}

// --- --pattern: invalid regex caught at startup ---

func TestPhase4_InvalidPatternRejectedAtStartup(t *testing.T) {
	_, errOut, code := Run(t, "run", "--no-pty",
		"--pattern", `(invalid`,
		"--",
		"echo", "x")
	if code != 2 {
		t.Errorf("expected exit 2 for invalid regex; got %d", code)
	}
	if !strings.Contains(errOut, "invalid regex") {
		t.Errorf("expected 'invalid regex' in stderr; got: %q", errOut)
	}
}

// --- .fernsicht.toml config loading ---

func TestPhase4_ConfigFileLoaded_PatternsApplied(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ".fernsicht.toml")
	cfgContent := `
[run]
default_unit = "epoch"

[[detection.patterns]]
name = "myorch"
regex = 'progress (\d+)/(\d+)'
n_capture = 1
total_capture = 2
`
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	_, errOut, code := Run(t, "run", "--no-pty", "--debug",
		"--config", cfgPath,
		"--",
		"bash", "-c", `
echo "progress 25/100"
echo "progress 50/100"
echo "progress 75/100"
`)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errOut)
	}
	if !strings.Contains(errOut, "custom:myorch") {
		t.Errorf("expected 'custom:myorch' parser to fire; got: %q", errOut)
	}
}

func TestPhase4_ConfigFileMissingIsSilent(t *testing.T) {
	_, errOut, code := Run(t, "run", "--no-pty",
		"--config", "/no/such/config.toml",
		"--",
		"echo", "ok")
	// Explicit missing config → error (per Load contract).
	if code != 2 {
		t.Errorf("expected exit 2 for missing explicit config; got %d", code)
	}
	if !strings.Contains(errOut, "config load") {
		t.Errorf("expected config-load error; got: %q", errOut)
	}
}
