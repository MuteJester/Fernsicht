package integration

import (
	"bytes"
	"context"
	"path/filepath"
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRunDigestFailure(t *testing.T) {
	dir := jobsDir(t)
	out, errOut, code := runIn(t, dir, "run", "--digest", "--name", "d", "--",
		"sh", "-c", "echo noisy; echo boom >&2; exit 3")
	if code != 3 || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !regexp.MustCompile(`^job 1 "d" · FAILED \(exit 3\)`).MatchString(out) {
		t.Fatalf("first line is not the digest head:\n%s", out)
	}
	if !strings.Contains(out, "  boom") {
		t.Errorf("digest misses the stderr line:\n%s", out)
	}
	for _, l := range strings.Split(out, "\n") {
		if l == "noisy" {
			t.Errorf("command output was streamed:\n%s", out)
		}
	}
	// The digest was read, so the session-start report stays quiet.
	if brief, _, _ := runIn(t, dir, "ls", "--brief"); brief != "" {
		t.Errorf("ls --brief after --digest = %q, want nothing", brief)
	}
}

func TestRunDigestSuccess(t *testing.T) {
	dir := jobsDir(t)
	out, _, code := runIn(t, dir, "run", "--digest", "--", "sh", "-c", "echo ok")
	if code != 0 || !regexp.MustCompile(`^job 1 ".*" · succeeded`).MatchString(out) {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

func TestRunDigestFlood(t *testing.T) {
	dir := jobsDir(t)
	out, _, code := runIn(t, dir, "run", "--digest", "--", "sh", "-c", "yes line | head -n 200000")
	if code != 0 || strings.Count(out, "\n") >= 10 {
		t.Fatalf("exit %d, %d lines:\n%.2000s", code, strings.Count(out, "\n"), out)
	}
	js, _, _ := runIn(t, dir, "status", "1", "--json")
	var rec struct {
		LogLines int64 `json:"log_lines"`
	}
	if err := json.Unmarshal([]byte(js), &rec); err != nil || rec.LogLines < 200000 {
		t.Fatalf("log lines %d (err %v):\n%.500s", rec.LogLines, err, js)
	}
}

func TestRunDigestInterrupted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signals")
	}
	dir := jobsDir(t)
	cmd := exec.Command(fernsicht(t), "run", "--digest", "--name", "s", "--", "sleep", "30")
	cmd.Env = append(os.Environ(), "FERNSICHT_STATE_DIR="+dir)
	var so bytes.Buffer
	cmd.Stdout = &so
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		out, _, _ := runIn(t, dir, "status", "s")
		if strings.Contains(out, "running") || time.Now().After(deadline) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	_ = cmd.Process.Signal(syscall.SIGINT)
	err := cmd.Wait()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	}
	if code != 130 || !strings.Contains(so.String(), "canceled") {
		t.Fatalf("exit %d (err %v):\n%s", code, err, so.String())
	}
}

func TestRunDigestConflicts(t *testing.T) {
	dir := jobsDir(t)
	for _, args := range [][]string{
		{"run", "--digest", "-d", "--", "true"},
		{"run", "--digest", "--output", "json", "--", "true"},
	} {
		_, errOut, code := runIn(t, dir, args...)
		if code != 2 || !strings.Contains(errOut, "--digest") {
			t.Errorf("%v: exit %d, stderr %q", args, code, errOut)
		}
	}
}

// A prompt must see end-of-input, not hang, when the caller's stdin is
// closed (the agent's background command), and pagers must not wait.
func TestRunDigestPromptGetsEOF(t *testing.T) {
	dir := jobsDir(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, fernsicht(t), "run", "--digest", "--", "python3", "-c",
		"import os; print('pager=' + os.environ.get('PAGER', '') + ',' + os.environ.get('GIT_PAGER', '')); input('Continue? ')")
	cmd.Env = append(os.Environ(), "FERNSICHT_STATE_DIR="+dir)
	var so bytes.Buffer
	cmd.Stdout = &so
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("run --digest hung on a prompt:\n%s", so.String())
	}
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 1 || !strings.Contains(so.String(), "EOFError") {
		t.Fatalf("err %v:\n%s", err, so.String())
	}
	if !strings.Contains(so.String(), "pager=cat,cat") {
		t.Errorf("pagers not disabled:\n%s", so.String())
	}
}

func TestRunDigestUnrecorded(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
	fernsicht(t)
	ro := filepath.Join(t.TempDir(), "ro")
	os.Mkdir(ro, 0o500)
	defer os.Chmod(ro, 0o700)
	out, errOut, code := run(t, "run", "--digest", "--state-dir", filepath.Join(ro, "state"), "--",
		"sh", "-c", "yes line | head -n 1000")
	if code != 255 || out != "" || strings.Count(errOut, "\n") != 1 || !strings.Contains(errOut, "--digest") {
		t.Fatalf("exit %d, stdout %d bytes, stderr %q", code, len(out), errOut)
	}
}
