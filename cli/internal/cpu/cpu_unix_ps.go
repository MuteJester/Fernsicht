//go:build unix && !linux

package cpu

import (
	"os/exec"
	"strconv"
	"strings"
)

func table() ([]Proc, error) {
	// -S adds the time of reaped children to their parent.
	out, err := exec.Command("ps", "-A", "-S", "-o", "pid=,ppid=,pgid=,time=").Output()
	if err != nil {
		return nil, err
	}
	var procs []Proc
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) != 4 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		pgid, e3 := strconv.Atoi(f[2])
		t, e4 := parsePSTime(f[3])
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
			continue
		}
		procs = append(procs, Proc{PID: pid, PPID: ppid, PGID: pgid, CPU: t})
	}
	return procs, nil
}
