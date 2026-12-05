package cpu

import (
	"io"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

// A command name may contain spaces and ')'.
func TestParseStat(t *testing.T) {
	line := "4242 (my (odd) name) S 7 4242 4242 0 -1 4194304 1 0 0 0 150 50 70 30 20 0 1 0 1 1 1"
	p, ok := parseStat(4242, line)
	if !ok || p.PPID != 7 || p.PGID != 4242 || p.CPU != 3*time.Second {
		t.Errorf("parseStat = %+v, %v", p, ok)
	}
	if _, ok := parseStat(1, "garbage"); ok {
		t.Error("parseStat accepted garbage")
	}
}

func TestParseStatRSS(t *testing.T) {
	line := "7 (x) S 1 7 7 0 -1 0 0 0 0 0 10 10 0 0 20 0 1 0 1 1 2560 18446744073709551615"
	p, ok := parseStat(7, line)
	if !ok || p.RSS != 2560*int64(os.Getpagesize()) {
		t.Errorf("parseStat = %+v, %v", p, ok)
	}
}

func TestParseSmapsRollup(t *testing.T) {
	in := "55f0-7ffd ---p 00000000 00:00 0 [rollup]\nRss:              120 kB\nPss:               40 kB\nPss_Anon:          30 kB\n"
	if got, ok := parsePss(in); !ok || got != 40*1024 {
		t.Errorf("parsePss = %d, %v", got, ok)
	}
	if _, ok := parsePss("Rss: 1 kB\n"); ok {
		t.Error("no Pss line accepted")
	}
}

func TestTreeUsageForkSharesPages(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not found")
	}
	script := "import os, time\nb = bytearray(80 * 1024 * 1024)\nfor _ in range(3):\n    if os.fork() == 0:\n        time.sleep(10); os._exit(0)\nprint('ready', flush=True)\ntime.sleep(10)\n"
	cmd := exec.Command(py, "-c", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // so the kill below reaches the forks
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	buf := make([]byte, 6)
	if _, err := io.ReadFull(out, buf); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	_, mem, err := TreeUsage(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	if mem < 60*1024*1024 || mem > 160*1024*1024 {
		t.Errorf("tree memory %d MB for one 80 MB buffer shared by 4 processes", mem/1024/1024)
	}
}
