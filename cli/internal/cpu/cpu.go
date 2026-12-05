// Package cpu measures the CPU time a job's processes have used, so a
// job that is silent but computing is not called stalled.
package cpu

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Proc is one row of the process table.
type Proc struct {
	PID, PPID, PGID int
	CPU             time.Duration // user + system time used so far
	RSS             int64         // resident memory, bytes (0 if unknown)
	// Start is when the process was created, where known (Windows);
	// zero elsewhere.
	Start time.Time
}

// TreeTime returns the CPU time used so far by root and its live
// descendants, plus (on unix) every process in the process group root
// leads, which catches children whose parent already exited.
func TreeTime(root int) (time.Duration, error) {
	cpu, _, err := TreeUsage(root)
	return cpu, err
}

// TreeUsage returns TreeTime and the resident memory of the same
// processes, in bytes.
func TreeUsage(root int) (time.Duration, int64, error) {
	procs, err := table()
	if err != nil {
		return 0, 0, err
	}
	cpu, rss := treeUsage(procs, root)
	if memOf != nil {
		if mem, ok := treeMem(procs, root, memOf); ok {
			rss = mem
		}
	}
	return cpu, rss, nil
}

// memOf, where the platform has one, is a process's memory with shared
// pages split among their sharers (Linux PSS); nil elsewhere.
var memOf func(pid int) (int64, bool)

// treeMem sums mem over the tree's processes, using a process's RSS
// when mem cannot read it; ok is false when mem read none of them.
func treeMem(procs []Proc, root int, mem func(int) (int64, bool)) (int64, bool) {
	var sum int64
	read := false
	for _, p := range treeMembers(procs, root) {
		if m, ok := mem(p.PID); ok {
			sum, read = sum+m, true
		} else {
			sum += p.RSS
		}
	}
	return sum, read
}

func treeTime(procs []Proc, root int) time.Duration {
	cpu, _ := treeUsage(procs, root)
	return cpu
}

func treeUsage(procs []Proc, root int) (time.Duration, int64) {
	var sum time.Duration
	var rss int64
	for _, p := range treeMembers(procs, root) {
		sum += p.CPU
		rss += p.RSS
	}
	return sum, rss
}

// treeMembers are root's descendants and, when the table has process
// groups, the members of group root.
func treeMembers(procs []Proc, root int) []Proc {
	children := map[int][]int{}
	byPID := map[int]Proc{}
	for _, p := range procs {
		byPID[p.PID] = p
	}
	for _, p := range procs {
		if p.PID == p.PPID {
			continue
		}
		// A "child" older than its parent got that PPID from an earlier
		// process whose PID was reused.
		if parent, ok := byPID[p.PPID]; ok && !p.Start.IsZero() && !parent.Start.IsZero() && p.Start.Before(parent.Start) {
			continue
		}
		children[p.PPID] = append(children[p.PPID], p.PID)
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
	out := make([]Proc, 0, len(in))
	for pid := range in {
		out = append(out, byPID[pid])
	}
	return out
}

// psReader reads the process table with ps. It asks for reaped
// children's time (-S) and, if this ps rejects that, reads without it
// from then on.
type psReader struct{ noS bool }

var psFields = []string{"-o", "pid=,ppid=,pgid=,time=,rss="}

// table runs ps through run (which gets ps's arguments) and parses it.
func (r *psReader) table(run func(args []string) ([]byte, error)) ([]Proc, error) {
	var out []byte
	err := errors.New("cpu: ps not run")
	if !r.noS {
		out, err = run(append([]string{"-A", "-S"}, psFields...))
		if err != nil {
			r.noS = true
		}
	}
	if r.noS {
		out, err = run(append([]string{"-A"}, psFields...))
	}
	if err != nil {
		return nil, err
	}
	return parsePS(string(out)), nil
}

// parsePS reads "pid ppid pgid time [rss KiB]" lines, skipping any it
// cannot parse.
func parsePS(out string) []Proc {
	var procs []Proc
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) != 4 && len(f) != 5 {
			continue
		}
		var rss int64
		if len(f) == 5 {
			kib, err := strconv.ParseInt(f[4], 10, 64)
			if err != nil {
				continue
			}
			rss = kib * 1024
		}
		pid, e1 := strconv.Atoi(f[0])
		ppid, e2 := strconv.Atoi(f[1])
		pgid, e3 := strconv.Atoi(f[2])
		t, e4 := parsePSTime(f[3])
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil {
			continue
		}
		procs = append(procs, Proc{PID: pid, PPID: ppid, PGID: pgid, CPU: t, RSS: rss})
	}
	return procs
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
