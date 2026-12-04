package cpu

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// userHZ is the kernel's USER_HZ, the unit of utime and stime in
// /proc/PID/stat; 100 on every mainstream Linux.
const userHZ = 100

func table() ([]Proc, error) {
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var procs []Proc
	for _, d := range dirs {
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/proc", d.Name(), "stat"))
		if err != nil {
			continue // exited meanwhile
		}
		if p, ok := parseStat(pid, string(b)); ok {
			procs = append(procs, p)
		}
	}
	return procs, nil
}

// parseStat reads ppid, pgrp and the CPU time from a /proc/PID/stat
// line: utime + stime, plus cutime + cstime so that children already
// reaped (a shell loop's short-lived commands) still count. The command name may hold spaces and parentheses, so fields
// are counted from the last ')'.
func parseStat(pid int, s string) (Proc, bool) {
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return Proc{}, false
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 22 {
		return Proc{}, false
	}
	ppid, e1 := strconv.Atoi(f[1])
	pgrp, e2 := strconv.Atoi(f[2])
	ut, e3 := strconv.ParseInt(f[11], 10, 64)
	st, e4 := strconv.ParseInt(f[12], 10, 64)
	cut, e5 := strconv.ParseInt(f[13], 10, 64)
	cst, e6 := strconv.ParseInt(f[14], 10, 64)
	pages, e7 := strconv.ParseInt(f[21], 10, 64)
	if e1 != nil || e2 != nil || e3 != nil || e4 != nil || e5 != nil || e6 != nil || e7 != nil {
		return Proc{}, false
	}
	return Proc{PID: pid, PPID: ppid, PGID: pgrp, CPU: time.Duration(ut+st+cut+cst) * time.Second / userHZ,
		RSS: pages * int64(os.Getpagesize())}, true
}
