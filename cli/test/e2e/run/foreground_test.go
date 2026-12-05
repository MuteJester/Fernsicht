// Foreground `fernsicht run`: the wrapped command's output, exit code,
// signals and progress parsing, through the built binary.
package run

import (
	"os/exec"
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

// --- Acceptance: `fernsicht run -- ls -la` ~= `ls -la` --------------

func TestIntegration_PassesThroughLsOutput(t *testing.T) {
	// Compare `fernsicht run -- ls /` against `ls /`. They should
	// produce the same lines (modulo timing); we just check that
	// well-known top-level entries (e.g., "etc", "usr") appear.
	out, _, code := Run(t, "run", "--", "ls", "/")
	if code != 0 {
		t.Fatalf("expected exit 0; got %d", code)
	}
	for _, want := range []string{"usr", "etc"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected ls output to include %q; got:\n%s", want, out)
		}
	}
}

// --- Acceptance: `fernsicht run -- false` exits 1 -------------------

func TestIntegration_MirrorsFalseExit(t *testing.T) {
	_, _, code := Run(t, "run", "--", "false")
	if code != 1 {
		t.Errorf("expected exit 1 from `false`; got %d", code)
	}
}

func TestIntegration_MirrorsArbitraryExit(t *testing.T) {
	_, _, code := Run(t, "run", "--", "sh", "-c", "exit 73")
	if code != 73 {
		t.Errorf("expected exit 73; got %d", code)
	}
}

// --- Stdio passthrough --------------------------------------------

func TestIntegration_StdoutPassthrough(t *testing.T) {
	out, _, code := Run(t, "run", "--", "echo", "alpha", "beta")
	if code != 0 {
		t.Fatalf("expected exit 0; got %d", code)
	}
	if got := strings.TrimSpace(out); got != "alpha beta" {
		t.Errorf("expected stdout 'alpha beta'; got %q", got)
	}
}

func TestIntegration_StderrPassthrough(t *testing.T) {
	_, errOut, code := Run(t, "run", "--", "sh", "-c", "echo to-stderr 1>&2")
	if code != 0 {
		t.Fatalf("expected exit 0; got %d", code)
	}
	if !strings.Contains(errOut, "to-stderr") {
		t.Errorf("expected 'to-stderr' on stderr; got: %q", errOut)
	}
}

// --- Acceptance: isatty check via --no-pty -------------------------

func TestIntegration_PythonIsattyFalseWithNoPty(t *testing.T) {
	// In pipe mode (--no-pty), the wrapped command's stdout is a
	// pipe, so isatty(stdout) is False. Even when the caller's
	// stdout is a pipe (as in this test), this is the explicit
	// expectation.
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	out, _, code := Run(t, "run", "--no-pty", "--",
		"python3", "-c", "import sys; print(sys.stdout.isatty())")
	if code != 0 {
		t.Fatalf("expected exit 0; got %d (stdout=%q)", code, out)
	}
	if got := strings.TrimSpace(out); got != "False" {
		t.Errorf("expected 'False' (stdout not a tty in --no-pty); got %q", got)
	}
}

// --- Unbuffer env applied -----------------------------------------

func TestIntegration_PythonUnbufferedEnvSet(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	out, _, code := Run(t, "run", "--no-pty", "--",
		"python3", "-c", "import os; print(os.environ.get('PYTHONUNBUFFERED'))")
	if code != 0 {
		t.Fatalf("expected exit 0; got %d", code)
	}
	if got := strings.TrimSpace(out); got != "1" {
		t.Errorf("expected PYTHONUNBUFFERED=1; got %q", got)
	}
}

// --- Error paths -------------------------------------------------

func TestIntegration_MissingSeparatorSuggestsFix(t *testing.T) {
	_, errOut, code := Run(t, "run", "python", "train.py")
	if code != 2 {
		t.Errorf("expected exit 2; got %d", code)
	}
	if !strings.Contains(errOut, "Did you mean: fernsicht run -- python train.py") {
		t.Errorf("expected helpful suggestion; got: %q", errOut)
	}
}

func TestIntegration_NoArgsToRun(t *testing.T) {
	_, errOut, code := Run(t, "run")
	if code != 2 {
		t.Errorf("expected exit 2; got %d", code)
	}
	if !strings.Contains(errOut, "missing wrapped command") {
		t.Errorf("expected 'missing wrapped command' message; got: %q", errOut)
	}
}

func TestIntegration_NonexistentWrappedCommand(t *testing.T) {
	_, errOut, code := Run(t, "run", "--", "/no/such/cmd/please")
	// Wrap-level failure → exit 254 (per Phase 1 design).
	if code != 254 {
		t.Errorf("expected exit 254 for nonexistent command; got %d", code)
	}
	if !strings.Contains(errOut, "[fernsicht] error:") {
		t.Errorf("expected '[fernsicht] error:' prefix; got: %q", errOut)
	}
}

func TestIntegration_UnknownFlag(t *testing.T) {
	_, errOut, code := Run(t, "run", "--no-such-flag", "--", "echo", "x")
	if code != 2 {
		t.Errorf("expected exit 2; got %d", code)
	}
	if !strings.Contains(errOut, "flag provided but not defined") {
		t.Errorf("expected flag error; got: %q", errOut)
	}
}

// --- --version / --help still work --------------------------------

func TestIntegration_VersionWorks(t *testing.T) {
	out, _, code := Run(t, "--version")
	if code != 0 {
		t.Errorf("expected exit 0; got %d", code)
	}
	if !strings.Contains(out, "fernsicht") {
		t.Errorf("expected 'fernsicht' in version output; got: %q", out)
	}
}

func TestIntegration_HelpWorks(t *testing.T) {
	out, _, code := Run(t, "--help")
	if code != 0 {
		t.Errorf("expected exit 0; got %d", code)
	}
	if !strings.Contains(out, "USAGE") {
		t.Errorf("expected 'USAGE' section in help; got first 100 chars: %q",
			out[:min(100, len(out))])
	}
}
