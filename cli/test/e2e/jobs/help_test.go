package jobs

import (
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

// Every job subcommand's --help / -h prints its usage and flags to
// stdout and exits 0 (and run's does not need a `--`).
func TestSubcommandHelp(t *testing.T) {
	cases := map[string][]string{
		"run":        {"Usage: fernsicht run", "-detach", "-name", "-stall-after", "-json"},
		"wait":       {"Usage: fernsicht wait", "-until", "-timeout", "-all", "-json"},
		"ls":         {"Usage: fernsicht ls", "-all", "-json", "-state-dir"},
		"status":     {"Usage: fernsicht status", "-json", "-state-dir"},
		"logs":       {"Usage: fernsicht logs", "-tail", "-errors", "-grep", "-all"},
		"stop":       {"Usage: fernsicht stop", "-state-dir"},
		"watch":      {"Usage: fernsicht watch", "-every", "-state-dir"},
		"doctor":     {"Usage: fernsicht doctor", "-state-dir"},
		"update":     {"Usage: fernsicht update", "-check"},
		"completion": {"Usage: fernsicht completion"},
		"demo":       {"Usage: fernsicht demo"},
	}
	for cmd, wants := range cases {
		for _, flag := range []string{"--help", "-h"} {
			t.Run(cmd+flag, func(t *testing.T) {
				out, errOut, code := RunIn(t, JobsDir(t), cmd, flag)
				if code != 0 {
					t.Fatalf("exit %d (stdout %q stderr %q)", code, out, errOut)
				}
				for _, w := range wants {
					if !strings.Contains(out, w) {
						t.Errorf("stdout missing %q:\n%s", w, out)
					}
				}
				if strings.Contains(out, "Removed in 1.0") {
					t.Errorf("help lists removed flags:\n%s", out)
				}
			})
		}
	}
}

// A --help after `--` belongs to the wrapped command.
func TestRunHelpAfterSeparatorIsTheCommands(t *testing.T) {
	out, _, code := RunIn(t, JobsDir(t), "run", "--", "sh", "-c", `echo "got $1"`, "sh", "--help")
	if code != 0 || !strings.Contains(out, "got --help") || strings.Contains(out, "Usage: fernsicht") {
		t.Fatalf("exit %d stdout %q", code, out)
	}
}

// Usage errors name each command's real flags.
func TestUsageLinesListFlags(t *testing.T) {
	dir := JobsDir(t)
	for cmd, want := range map[string]string{
		"status": "Usage: fernsicht status <job> [--json]",
		"logs":   "Usage: fernsicht logs <job> [--tail N] [--errors] [--grep RE] [--all]",
	} {
		_, errOut, code := RunIn(t, dir, cmd)
		if code != 64 || !strings.Contains(errOut, want) {
			t.Errorf("%s: exit %d stderr %q, want %q", cmd, code, errOut, want)
		}
	}
}
