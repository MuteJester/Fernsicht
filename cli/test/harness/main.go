// Package harness is the shared ground of fernsicht's end-to-end test
// suites (test/e2e/<suite>) and scenarios (test/scenarios): it builds
// the binary once per suite, isolates every run from the developer's
// own state, config and agent sessions, and provides helpers to run
// commands, read jobs and cards, and fake ntfy, codex and MCP peers.
//
// Each suite package starts with
//
//	func TestMain(m *testing.M) { harness.Main(m) }
package harness

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

var (
	// CLIRoot is the cli/ module directory; RepoRoot the repository.
	CLIRoot, RepoRoot = roots()
)

func roots() (string, string) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		panic("harness: cannot locate source")
	}
	cli := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	return cli, filepath.Dir(cli)
}

// Main isolates the suite and runs it: a temporary state directory and
// config home (a real ntfy topic in the developer's config would get a
// push from every test job), no Codex or Claude Code session in the
// environment (cards name the agent from it, and a detached job would
// message the developer's session), then m.Run.
func Main(m *testing.M) {
	dir, err := os.MkdirTemp("", "fernsicht-e2e-")
	if err != nil {
		panic(err)
	}
	binTmpDir = dir
	_ = os.Setenv("FERNSICHT_STATE_DIR", filepath.Join(dir, "state"))
	_ = os.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg-config"))
	if d := os.Getenv(CoverDirEnv); d != "" {
		_ = os.Setenv("GOCOVERDIR", d)
	}
	for _, k := range []string{"CODEX_THREAD_ID", "CLAUDECODE", "CLAUDE_CODE_SESSION_ID", "FERNSICHT_AGENT", "FERNSICHT_VIA"} {
		_ = os.Unsetenv(k)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// CoverDirEnv names a directory for coverage data: when set, the
// binary is built with coverage on and every run of it writes there
// (test/check sets it to measure what the end-to-end tests exercise).
const CoverDirEnv = "FERNSICHT_E2E_COVERDIR"

// TempRoot is the suite's temporary directory: state and config homes
// live under it.
func TempRoot() string { return binTmpDir }
