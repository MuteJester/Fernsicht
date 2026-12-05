package harness

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func BriefLines(out string) []string {
	out = strings.TrimRight(out, "\n")
	if out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

// RunFrom is runIn with the command started in cwd.
func RunFrom(t *testing.T, dir, cwd string, args ...string) (string, int) {
	t.Helper()
	cmd := exec.Command(Fernsicht(t), args...)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "FERNSICHT_STATE_DIR="+dir)
	out, err := cmd.Output()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	return string(out), code
}
