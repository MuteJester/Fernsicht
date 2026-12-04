// Package cpu measures the CPU time a job's processes have used, so a
// job that is silent but computing is not called stalled.
package cpu

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Proc is one row of the process table.
type Proc struct {
	PID, PPID, PGID int
	CPU             time.Duration // user + system time used so far
}

// TreeTime returns the CPU time used so far by root and its live
// descendants, plus (on unix) every process in the process group root
// leads, which catches children whose parent already exited.
func TreeTime(root int) (time.Duration, error) {
	procs, err := table()
	if err != nil {
		return 0, err
	}
	return treeTime(procs, root), nil
}

func treeTime(procs []Proc, root int) time.Duration {
	children := map[int][]int{}
	byPID := map[int]Proc{}
	for _, p := range procs {
		byPID[p.PID] = p
		if p.PID != p.PPID {
			children[p.PPID] = append(children[p.PPID], p.PID)
		}
	}
	in := map[int]bool{}
	var walk func(int)
	walk = func(pid int) {
		if in[pid] {
			return
		}
		if _, ok := byPID[pid]; !ok {
			return
		}
		in[pid] = true
		for _, c := range children[pid] {
			walk(c)
		}
	}
	walk(root)
	for _, p := range procs {
		if root > 0 && p.PGID == root {
			walk(p.PID)
		}
	}
	var sum time.Duration
	for pid := range in {
		sum += byPID[pid].CPU
	}
	return sum
}

// parsePSTime parses ps's cumulative time, [[dd-]hh:]mm:ss[.cc].
func parsePSTime(s string) (time.Duration, error) {
	bad := fmt.Errorf("cpu: bad ps time %q", s)
	var days int
	if i := strings.IndexByte(s, '-'); i >= 0 {
		d, err := strconv.Atoi(s[:i])
		if err != nil {
			return 0, bad
		}
		days, s = d, s[i+1:]
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, bad
	}
	secs, err := strconv.ParseFloat(parts[len(parts)-1], 64)
	if err != nil {
		return 0, bad
	}
	total := time.Duration(secs * float64(time.Second))
	unit := time.Minute
	for i := len(parts) - 2; i >= 0; i-- {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return 0, bad
		}
		total += time.Duration(n) * unit
		unit *= 60
	}
	return total + time.Duration(days)*24*time.Hour, nil
}
