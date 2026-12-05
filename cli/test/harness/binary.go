package harness

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

var (
	binPath     string
	binBuildErr error
	binOnce     sync.Once
	binTmpDir   string
)

// Fernsicht returns the path to a freshly-built binary, building once
// per test process. Skips on Windows (Phase 1 uses pipe-mode fallback
// there but the integration tests assume a unix shell environment).
func Fernsicht(t *testing.T) string {
	t.Helper()
	// Only the Windows-named tests avoid unix shell tools.
	if runtime.GOOS == "windows" && !strings.Contains(t.Name(), "Windows") {
		t.Skip("integration tests require unix shell tools")
	}
	if binTmpDir == "" {
		// Without harness.Main the tests would build into cli/ and run
		// with the developer's real config (and its ntfy topic).
		t.Fatal("this suite has no TestMain: add func TestMain(m *testing.M) { harness.Main(m) }")
	}
	binOnce.Do(func() {
		out := filepath.Join(binTmpDir, "fernsicht")
		if runtime.GOOS == "windows" {
			out += ".exe"
		}
		args := []string{"build", "-o", out}
		if os.Getenv(CoverDirEnv) != "" {
			// Every run of this binary adds to the coverage data in
			// GOCOVERDIR (set by Main).
			args = append(args, "-cover", "-covermode=atomic", "-coverpkg=github.com/MuteJester/fernsicht/cli/...")
		}
		cmd := exec.Command("go", append(args, "github.com/MuteJester/fernsicht/cli/cmd/fernsicht")...)
		cmd.Dir = CLIRoot // build from the module root
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			binBuildErr = err
			t.Logf("build stderr: %s", stderr.String())
			return
		}
		binPath = out
	})
	if binBuildErr != nil {
		t.Fatalf("failed to build fernsicht binary: %v", binBuildErr)
	}
	return binPath
}

// Run invokes the binary with the given args and returns stdout,
// stderr, and the exit code.
func Run(t *testing.T, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	cmd := exec.Command(Fernsicht(t), args...)
	var so, se bytes.Buffer
	cmd.Stdout = &so
	cmd.Stderr = &se
	err := cmd.Run()
	exitCode = 0
	if err != nil {
		var exitErr *exec.ExitError
		if eErr, ok := err.(*exec.ExitError); ok {
			exitErr = eErr
			exitCode = exitErr.ExitCode()
		} else {
			t.Fatalf("unexpected error running binary: %v", err)
		}
	}
	return so.String(), se.String(), exitCode
}
