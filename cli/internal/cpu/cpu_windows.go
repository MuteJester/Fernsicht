package cpu

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// table lists processes with their parents and CPU times. Windows has
// no process groups here: PGID is 0 and only the parent chain counts.
func table() ([]Proc, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	if err := windows.Process32First(snap, &e); err != nil {
		return nil, err
	}
	var procs []Proc
	for {
		cpu, start := procTimes(e.ProcessID)
		procs = append(procs, Proc{PID: int(e.ProcessID), PPID: int(e.ParentProcessID), CPU: cpu, Start: start})
		if err := windows.Process32Next(snap, &e); err != nil {
			break
		}
	}
	return procs, nil
}

// procTimes is a process's kernel plus user time and its creation
// time, or zeros if it cannot be opened (another user's process, or
// exited meanwhile).
func procTimes(pid uint32) (time.Duration, time.Time) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, time.Time{}
	}
	defer windows.CloseHandle(h)
	var c, x, k, u windows.Filetime
	if err := windows.GetProcessTimes(h, &c, &x, &k, &u); err != nil {
		return 0, time.Time{}
	}
	ticks := func(f windows.Filetime) int64 { return int64(f.HighDateTime)<<32 | int64(f.LowDateTime) }
	return time.Duration(ticks(k)+ticks(u)) * 100, time.Unix(0, c.Nanoseconds()) // 100 ns units
}
