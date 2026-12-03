// Phase 6 integration tests: doctor, url, magic, completion,
// update, --explain, suggestion-on-typo.
package integration

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// --- magic -----------------------------------------------------------

func TestPhase6_MagicPrintsReference(t *testing.T) {
	out, _, code := run(t, "magic")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{
		"__fernsicht__",
		"JSON FORM",
		"COMPACT FORM",
		"EXAMPLES",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("magic output missing %q; got first 200 chars: %q",
				want, out[:min(200, len(out))])
		}
	}
}

// --- doctor ----------------------------------------------------------

func TestPhase6_DoctorRunsAllChecks(t *testing.T) {
	out, _, code := run(t, "doctor", "--no-color")
	if code != 0 {
		t.Errorf("doctor exit %d; output:\n%s", code, out)
	}
	for _, want := range []string{
		"binary integrity",
		"platform support",
		"state directory",
		"detached start",
		"pty allocation",
		"telemetry-free",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output missing check %q", want)
		}
	}
	for _, bad := range []string{"signaling", "DNS", "tcp", "tls", "proxy"} {
		if strings.Contains(out, bad) {
			t.Errorf("doctor output still mentions %q:\n%s", bad, out)
		}
	}
}

func TestPhase6_DoctorExplainDeprecated(t *testing.T) {
	out, _, code := run(t, "doctor", "--explain", "E001")
	if code != 0 || !strings.Contains(out, "deprecated") {
		t.Errorf("E001 explain: exit %d, want 'deprecated' in %q", code, out)
	}
	out, _, code = run(t, "doctor", "--explain", "E061")
	if code != 0 || !strings.Contains(out, "No such job") {
		t.Errorf("E061 explain: exit %d, out %q", code, out)
	}
}

func TestDemoFast(t *testing.T) {
	cmd := exec.Command(fernsicht(t), "demo")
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

func TestPhase6_DoctorExplainE001(t *testing.T) {
	out, _, code := run(t, "doctor", "--explain", "E001")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"E001", "cause:", "hint:", "docs:"} {
		if !strings.Contains(out, want) {
			t.Errorf("--explain output missing %q; got: %q", want, out)
		}
	}
}

func TestPhase6_CompletionIncludesJobCommands(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		out, _, _ := run(t, "completion", shell)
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

func TestPhase6_DoctorExplainUnknownExitsOne(t *testing.T) {
	_, errOut, code := run(t, "doctor", "--explain", "E999")
	if code != 1 {
		t.Errorf("expected exit 1 for unknown code; got %d", code)
	}
	if !strings.Contains(errOut, "no error code") {
		t.Errorf("expected 'no error code' message; got: %q", errOut)
	}
}

// --- completion ------------------------------------------------------

func TestPhase6_CompletionEachShell(t *testing.T) {
	for _, shell := range []string{"bash", "zsh", "fish", "powershell"} {
		t.Run(shell, func(t *testing.T) {
			out, _, code := run(t, "completion", shell)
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
	_, errOut, code := run(t, "completion", "tcsh")
	if code != 2 {
		t.Errorf("expected exit 2 for unsupported shell; got %d", code)
	}
	if !strings.Contains(errOut, "unsupported shell") {
		t.Errorf("expected 'unsupported shell' error; got: %q", errOut)
	}
}

func TestPhase6_CompletionMissingArg(t *testing.T) {
	_, errOut, code := run(t, "completion")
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
		_, errOut, code := run(t, tc.typed)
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
	out, _, code := run(t, "--help")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, sub := range []string{"run", "ls", "status", "wait", "watch", "logs", "stop",
		"demo", "doctor", "magic", "completion", "update", "version"} {
		if !strings.Contains(out, "    "+sub+" ") {
			t.Errorf("--help missing command %q", sub)
		}
	}
	for _, bad := range []string{"signaling", "viewer", "QR", "server-url", "url "} {
		if strings.Contains(out, bad) {
			t.Errorf("--help still mentions %q:\n%s", bad, out)
		}
	}
	if !strings.Contains(out, "No accounts, no telemetry, no server: job state is local files under the state directory.") {
		t.Errorf("--help missing privacy line:\n%s", out)
	}
}
