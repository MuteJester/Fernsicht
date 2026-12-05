//go:build unix

package harness

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// FakeCodex puts a `codex` first on PATH that appends its arguments,
// one call per line, to the returned file (after sleeping sleepSec).
func FakeCodex(t *testing.T, sleepSec int) string {
	t.Helper()
	bin := t.TempDir()
	calls := filepath.Join(t.TempDir(), "calls")
	// exec: a kill on timeout reaches the sleep itself, leaving no orphan.
	script := "#!/bin/sh\n[ " + strconv.Itoa(sleepSec) + " -gt 0 ] && exec sleep " + strconv.Itoa(sleepSec) + "\nprintf '%s\\n' \"$*\" >> '" + calls + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return calls
}

// SupervisorGone waits until job id's supervisor process has exited.
func SupervisorGone(t *testing.T, dir string, id int, d time.Duration) bool {
	t.Helper()
	pid := ReadJob(t, dir, id).SupervisorPID
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if pid <= 0 || syscall.Kill(pid, 0) != nil {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func ReadCalls(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

func Ended(r job.Record) bool { return r.EndedAt != nil }
