//go:build unix

package wrap

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRun_SIGINTKillsEntireProcessTree(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("process group signaling not implemented on Windows")
	}
	// The point of process-group signaling: a wrapped command that
	// spawns children, then we send a single SIGINT, and EVERY
	// member of the group dies. Without setpgid, the children would
	// outlive the parent we directly signaled.
	//
	// We use a Python helper that spawns a child process, records
	// its pid to a file, then sleeps. SIGINT to the group should
	// kill both the parent and the child.
	tmp, err := os.MkdirTemp("", "wrap-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(tmp)
	pidfile := filepath.Join(tmp, "child.pid")

	// Python so signal handling is predictable across distros.
	// Parent: spawn `sleep 60` as a separate process, record its
	// pid, then sleep ourselves. Both processes are in the same
	// pgid (created by configureProcessGroup on the parent).
	script := fmt.Sprintf(`
import os, subprocess, sys, time
p = subprocess.Popen(["sleep", "60"])
open(%q, "w").write(str(p.pid))
sys.stdout.flush()
time.sleep(60)
`, pidfile)

	sigCh := make(chan os.Signal, 1)
	done := make(chan Result)
	go func() {
		res, _ := Run(context.Background(), Options{
			Command:      "python3",
			Args:         []string{"-c", script},
			Stdout:       io.Discard,
			Stderr:       io.Discard,
			SignalSource: sigCh,
		})
		done <- res
	}()

	// Wait for the child pid to be recorded.
	deadline := time.Now().Add(3 * time.Second)
	var childPid int
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(pidfile); err == nil && len(data) > 0 {
			fmt.Sscanf(string(data), "%d", &childPid)
			if childPid > 0 {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if childPid == 0 {
		t.Skip("python3 / sleep child didn't start within 3s; environment may lack python3")
	}

	// SIGINT to the wrapper → forwarded to the group → both die.
	sigCh <- syscall.SIGINT

	select {
	case <-done:
		// Give the kernel a moment to reap the child.
		time.Sleep(50 * time.Millisecond)
		// kill(pid, 0) probes existence: nil → still running.
		if err := syscall.Kill(childPid, 0); err == nil {
			_ = syscall.Kill(childPid, syscall.SIGKILL)
			t.Errorf("child (pid %d) survived SIGINT to its parent's group", childPid)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run didn't return within 5s of SIGINT")
	}
}

func TestRunPtySignalReachesGroupChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no pty on windows")
	}
	if f, err := os.OpenFile("/dev/ptmx", os.O_RDWR, 0); err != nil {
		t.Skipf("/dev/ptmx unavailable: %v", err)
	} else {
		f.Close()
	}
	pidfile := filepath.Join(t.TempDir(), "sleep.pid")
	// HUP is ignored so a pty hangup cannot kill sleep: only group-signal delivery can.
	sigCh := make(chan os.Signal, 1)
	done := make(chan struct{})
	var warn bytes.Buffer
	go func() {
		_, _ = Run(context.Background(), Options{
			Command: "sh", Args: []string{"-c", "trap '' HUP; sleep 30 & echo $! > " + pidfile + "; wait"},
			ForcePty: true, Stdout: io.Discard, Stderr: &warn,
			SignalSource: sigCh,
		})
		close(done)
	}()
	var sleepPid int
	for dl := time.Now().Add(3 * time.Second); time.Now().Before(dl) && sleepPid == 0; time.Sleep(20 * time.Millisecond) {
		if data, err := os.ReadFile(pidfile); err == nil {
			fmt.Sscanf(strings.TrimSpace(string(data)), "%d", &sleepPid)
		}
	}
	if sleepPid == 0 {
		t.Fatal("child sleep pid not recorded")
	}
	sigCh <- syscall.SIGTERM
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("Run did not return promptly after SIGTERM in pty mode (stderr=%q)", warn.String())
	}
	// The background sleep must die too (group delivery).
	dead := false
	for dl := time.Now().Add(3 * time.Second); time.Now().Before(dl); time.Sleep(20 * time.Millisecond) {
		if err := syscall.Kill(sleepPid, 0); err == syscall.ESRCH {
			dead = true
			break
		}
	}
	if !dead {
		_ = syscall.Kill(sleepPid, syscall.SIGKILL)
		t.Fatalf("background sleep (pid %d) survived SIGTERM in pty mode", sleepPid)
	}
	if strings.Contains(warn.String(), "pty allocation failed") {
		t.Fatalf("fell back to pipe mode: %s", warn.String())
	}
}

// A command that exits immediately must not lose output still buffered
// in the pty: closing the master before draining it discarded it.
func TestRunPty_FastExitKeepsOutput(t *testing.T) {
	for i := 0; i < 200; i++ {
		var stdout bytes.Buffer
		_, err := Run(context.Background(), Options{
			Command:  "sh",
			Args:     []string{"-c", "echo hi"},
			ForcePty: true,
			Stdin:    bytes.NewReader(nil),
			Stdout:   &stdout,
			Stderr:   io.Discard,
		})
		if err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
		if !strings.Contains(stdout.String(), "hi") {
			t.Fatalf("run %d: output lost, got %q", i, stdout.String())
		}
	}
}
