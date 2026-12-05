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
	// A loaded CI runner can start the busy loop late (PowerShell on
	// Windows): pass on the first one-second window that shows it.
	cmd := busyCmd()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	time.Sleep(warmUp())
	var d time.Duration
	for try := 0; try < 8; try++ {
		a, err := TreeTime(cmd.Process.Pid)
		if err != nil {
			t.Fatalf("TreeTime: %v", err)
		}
		time.Sleep(time.Second)
		b, err := TreeTime(cmd.Process.Pid)
		if err != nil {
			t.Fatalf("TreeTime: %v", err)
		}
		if d = b - a; d >= 300*time.Millisecond {
			return
		}
	}
	t.Errorf("busy child used %v in its last 1s window, want >= 300ms", d)
}

func TestTreeTimeIdleChild(t *testing.T) {
	if d := growth(t, idleCmd()); d > 50*time.Millisecond {
		t.Errorf("idle child used %v in 1s, want < 50ms", d)
	}
}

// A child created before its "parent" got that PPID from a process
// whose PID was later reused (Windows has no reparenting).
func TestTreeTimeSkipsReusedParentPID(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	procs := []Proc{
		{PID: 10, PPID: 1, CPU: time.Second, Start: t0},
		{PID: 11, PPID: 10, CPU: 2 * time.Second, Start: t0.Add(time.Second)},  // real child
		{PID: 12, PPID: 10, CPU: 4 * time.Second, Start: t0.Add(-time.Hour)},   // older: stale PPID
		{PID: 13, PPID: 12, CPU: 8 * time.Second, Start: t0.Add(-time.Minute)}, // its child
		{PID: 14, PPID: 11, CPU: 16 * time.Second},                             // no start known: kept
	}
	if got := treeTime(procs, 10); got != 19*time.Second {
		t.Errorf("treeTime = %v, want 19s", got)
	}
}

// ps without -S support: the table is read again without it, and later
// calls skip -S.
func TestPSTableFallsBackWithoutS(t *testing.T) {
	var calls [][]string
	run := func(args []string) ([]byte, error) {
		calls = append(calls, args)
		for _, a := range args {
			if a == "-S" {
				return nil, errFake
			}
		}
		return []byte("  10     1    10   0:01.00\n  11    10    10   0:02.00\n"), nil
	}
	var ps psReader
	for i := 0; i < 2; i++ {
		procs, err := ps.table(run)
		if err != nil || len(procs) != 2 || procs[1].CPU != 2*time.Second {
			t.Fatalf("call %d: %+v, %v", i, procs, err)
		}
	}
	if len(calls) != 3 {
		t.Errorf("ps ran %d times, want 3 (with -S, without, without): %q", len(calls), calls)
	}
}

func TestPSTableReportsFailure(t *testing.T) {
	var ps psReader
	if _, err := ps.table(func([]string) ([]byte, error) { return nil, errFake }); err == nil {
		t.Error("no error when ps fails both ways")
	}
}

var errFake = fakeErr("ps: failed")

type fakeErr string

func (e fakeErr) Error() string { return string(e) }

func TestParsePSWithRSS(t *testing.T) {
	procs := parsePS("  10     1    10   0:01.00  2048\n  11    10    10   0:02.00   1024\n")
	if len(procs) != 2 || procs[0].RSS != 2048*1024 || procs[1].CPU != 2*time.Second {
		t.Errorf("parsePS = %+v", procs)
	}
}

func TestTreeUsageRSSGrows(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	cmd := exec.Command(py, "-c", "b = bytearray(60 * 1024 * 1024); import time; time.sleep(10)")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, rss, err := TreeUsage(cmd.Process.Pid)
		if err != nil {
			t.Fatal(err)
		}
		if rss >= 30*1024*1024 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Error("RSS of a 60 MB process never reached 30 MB")
}

func TestMemCacheThrottlesAndSkipsSingle(t *testing.T) {
	reads := 0
	read := func(pid int) (int64, bool) { reads++; return int64(pid) * 10, true }
	c := &memCache{ttl: time.Minute}
	t0 := time.Unix(1000, 0)
	if _, ok := c.tree([]Proc{{PID: 1, RSS: 5}}, t0, read); ok || reads != 0 {
		t.Fatalf("single process read %d times (ok %v)", reads, ok)
	}
	two := []Proc{{PID: 1, RSS: 5}, {PID: 2, RSS: 7}}
	if m, ok := c.tree(two, t0, read); !ok || m != 30 || reads != 2 {
		t.Fatalf("first: %d %v reads %d", m, ok, reads)
	}
	if m, _ := c.tree(two, t0.Add(30*time.Second), read); m != 30 || reads != 2 {
		t.Fatalf("within ttl: %d reads %d", m, reads)
	}
	three := append(two, Proc{PID: 3, RSS: 9})
	if m, _ := c.tree(three, t0.Add(40*time.Second), read); m != 60 || reads != 3 {
		t.Fatalf("new member: %d reads %d", m, reads)
	}
	if _, _ = c.tree(three, t0.Add(2*time.Minute), read); reads != 6 {
		t.Fatalf("after ttl: reads %d", reads)
	}
}
