package cpu

import (
	"os/exec"
	"runtime"
	"testing"
	"time"
)

func TestTreeTimeSelectsTree(t *testing.T) {
	procs := []Proc{
		{PID: 10, PPID: 1, PGID: 10, CPU: 1 * time.Second},   // root
		{PID: 11, PPID: 10, PGID: 10, CPU: 2 * time.Second},  // child
		{PID: 12, PPID: 11, PGID: 12, CPU: 4 * time.Second},  // grandchild in its own group
		{PID: 13, PPID: 1, PGID: 10, CPU: 8 * time.Second},   // orphan still in the group
		{PID: 20, PPID: 1, PGID: 20, CPU: 16 * time.Second},  // unrelated
		{PID: 21, PPID: 20, PGID: 20, CPU: 32 * time.Second}, // unrelated child
	}
	if got := treeTime(procs, 10); got != 15*time.Second {
		t.Errorf("treeTime = %v, want 15s", got)
	}
	if got := treeTime(procs, 99); got != 0 {
		t.Errorf("unknown root = %v, want 0", got)
	}
}

func TestParsePSTime(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"0:01.50":     1500 * time.Millisecond,
		"1:02:03.04":  time.Hour + 2*time.Minute + 3*time.Second + 40*time.Millisecond,
		"12-01:00:00": 12*24*time.Hour + time.Hour,
		"00:00:07":    7 * time.Second,
	} {
		got, err := parsePSTime(in)
		if err != nil || got != want {
			t.Errorf("parsePSTime(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := parsePSTime("x:y"); err == nil {
		t.Error("parsePSTime accepted garbage")
	}
}

func busyCmd() *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.Command("powershell", "-NoProfile", "-Command", "while($true){}")
	}
	return exec.Command("sh", "-c", "while :; do :; done")
}

func idleCmd() *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.Command("powershell", "-NoProfile", "-Command", "Start-Sleep 10")
	}
	return exec.Command("sleep", "10")
}

// warmUp lets an interpreter finish starting before sampling:
// PowerShell takes over a second on a CI runner.
func warmUp() time.Duration {
	if runtime.GOOS == "windows" {
		return 4 * time.Second
	}
	return 700 * time.Millisecond
}

// growth samples cmd's tree time over one second, after a warm-up.
func growth(t *testing.T, cmd *exec.Cmd) time.Duration {
	t.Helper()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	time.Sleep(warmUp())
	a, err := TreeTime(cmd.Process.Pid)
	if err != nil {
		t.Fatalf("TreeTime: %v", err)
	}
	time.Sleep(time.Second)
	b, err := TreeTime(cmd.Process.Pid)
	if err != nil {
		t.Fatalf("TreeTime: %v", err)
	}
	return b - a
}

func TestTreeTimeGrowsForBusyChild(t *testing.T) {
	if d := growth(t, busyCmd()); d < 300*time.Millisecond {
		t.Errorf("busy child used %v in 1s, want >= 300ms", d)
	}
}

func TestTreeTimeIdleChild(t *testing.T) {
	if d := growth(t, idleCmd()); d > 50*time.Millisecond {
		t.Errorf("idle child used %v in 1s, want < 50ms", d)
	}
}
