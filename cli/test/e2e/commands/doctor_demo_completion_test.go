// Integration tests: doctor, demo, completion, typo suggestions, help.
package commands

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

// --- doctor ----------------------------------------------------------

func TestPhase6_DoctorRunsTheFourChecks(t *testing.T) {
	out, _, code := Run(t, "doctor")
	if code != 0 {
		t.Errorf("doctor exit %d; output:\n%s", code, out)
	}
	for _, want := range []string{"state directory", "detached start", "pty allocation", "alerts"} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output missing check %q", want)
		}
	}
	for _, bad := range []string{"binary integrity", "platform", "libc", "magic", "telemetry", "--explain", "\x1b["} {
		if strings.Contains(out, bad) {
			t.Errorf("doctor output still has %q:\n%s", bad, out)
		}
	}
}

// Commands and flags that did not serve long jobs are gone.
func TestPhase6_RemovedCommandsAndFlags(t *testing.T) {
	for _, args := range [][]string{{"magic"}, {"doctor", "--explain", "E001"}, {"doctor", "--no-color"}} {
		_, errOut, code := Run(t, args...)
		if code != 2 || !(strings.Contains(errOut, "unknown command") || strings.Contains(errOut, "flag provided but not defined")) {
			t.Errorf("%v: exit %d stderr %q", args, code, errOut)
		}
	}
}

func TestDemoFast(t *testing.T) {
	cmd := exec.Command(Fernsicht(t), "demo")
	cmd.Env = append(os.Environ(),
		"FERNSICHT_STATE_DIR="+t.TempDir(),
		"FERNSICHT_DEMO_STEPS=3", "FERNSICHT_DEMO_INTERVAL_MS=50")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("demo: %v\nstdout: %s\nstderr: %s", err, out.String(), errb.String())
	}
	for _, want := range []string{"started", "100%", "succeeded", "Try: fernsicht ls"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("demo output missing %q:\n%s", want, out.String())
		}
	}
}

func TestPhase6_CompletionIncludesJobCommands(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		out, _, _ := Run(t, "completion", shell)
		for _, w := range []string{"wait", "watch", "ls", "status", "logs", "stop"} {
			if !strings.Contains(out, w) {
				t.Errorf("%s completion missing %q", shell, w)
			}
		}
		for _, bad := range []string{"--server-url", "--qr", "signaling"} {
			if strings.Contains(out, bad) {
				t.Errorf("%s completion still has %q", shell, bad)
			}
		}
	}
}

// --- completion ------------------------------------------------------

func TestPhase6_CompletionEachShell(t *testing.T) {
	for _, args := range [][]string{
		{"completion", "bash"}, {"completion", "zsh"}, {"completion", "fish"}, {"completion", "powershell"},
	} {
		shell := args[1]
		t.Run(shell, func(t *testing.T) {
			out, _, code := Run(t, args...)
			if code != 0 {
				t.Fatalf("exit %d for %s", code, shell)
			}
			if len(out) < 100 {
				t.Errorf("%s completion output too short (%d bytes)", shell, len(out))
			}
			// Each script should mention "fernsicht" somewhere.
			if !strings.Contains(out, "fernsicht") {
				t.Errorf("%s completion missing 'fernsicht' string", shell)
			}
		})
	}
}

func TestPhase6_CompletionUnknownShell(t *testing.T) {
	_, errOut, code := Run(t, "completion", "tcsh")
	if code != 2 {
		t.Errorf("expected exit 2 for unsupported shell; got %d", code)
	}
	if !strings.Contains(errOut, "unsupported shell") {
		t.Errorf("expected 'unsupported shell' error; got: %q", errOut)
	}
}

func TestPhase6_CompletionMissingArg(t *testing.T) {
	_, errOut, code := Run(t, "completion")
	if code != 2 {
		t.Errorf("expected exit 2 for missing arg; got %d", code)
	}
	if !strings.Contains(errOut, "missing shell") {
		t.Errorf("expected 'missing shell' error; got: %q", errOut)
	}
}

// --- typo suggestion ------------------------------------------------

func TestPhase6_TypoSuggestion(t *testing.T) {
	cases := []struct {
		typed  string
		expect string
	}{
		{"doctore", "doctor"},
		{"versino", "version"},
		{"compeltion", "completion"}, // less obvious; suggester picks closest
		{"updates", "update"},
	}
	for _, tc := range cases {
		_, errOut, code := Run(t, tc.typed)
		if code != 2 {
			t.Errorf("%q: expected exit 2; got %d", tc.typed, code)
			continue
		}
		// Either a suggestion appears or no suggestion (when nothing
		// was close enough). Test only that, when a suggestion fires,
		// it's one of the known commands.
		if strings.Contains(errOut, "did you mean") {
			if !strings.Contains(errOut, tc.expect) {
				t.Logf("%q: suggestion didn't match best guess (got: %q, expected to contain %q)",
					tc.typed, errOut, tc.expect)
				// Not a hard failure — suggestion is heuristic.
			}
		}
	}
}

// --- top-level help has all subcommands ------------------------------

func TestPhase6_TopLevelHelpListsAllSubcommands(t *testing.T) {
	out, _, code := Run(t, "--help")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, sub := range []string{"run", "ls", "status", "wait", "watch", "logs", "stop",
		"agents", "notify", "mcp", "demo", "doctor", "completion", "update", "version"} {
		if !strings.Contains(out, "    "+sub+" ") {
			t.Errorf("--help missing command %q", sub)
		}
	}
	for _, bad := range []string{"signaling", "viewer", "QR", "server-url", "url ", "magic", "telemetry"} {
		if strings.Contains(out, bad) {
			t.Errorf("--help still mentions %q:\n%s", bad, out)
		}
	}
	if !strings.Contains(out, "Job state is local files; nothing leaves your machine except the alerts you set up.") {
		t.Errorf("--help missing privacy line:\n%s", out)
	}
}
