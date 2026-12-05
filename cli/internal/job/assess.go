package job

import (
	"os"
	"time"
)

// LostAfter is how long a running job may go without a heartbeat before
// it is considered lost.
const LostAfter = 2 * time.Minute

// Probe supplies the environment facts Assess needs.
type Probe struct {
	Host     string
	PIDAlive func(pid int) bool
}

// LocalProbe probes the current host.
func LocalProbe() Probe {
	h, _ := os.Hostname()
	return Probe{Host: h, PIDAlive: pidAlive}
}

// Assess derives read-time fields (elapsed, quiet, lost, stalled) on a
// copy of rec. The input is not modified.
func Assess(rec Record, now time.Time, p Probe) Record {
	r := rec
	end := now
	if r.EndedAt != nil {
		end = *r.EndedAt
	}
	r.ElapsedSec = end.Sub(r.StartedAt).Seconds()
	last := r.StartedAt
	if r.LastOutputAt != nil {
		last = *r.LastOutputAt
	}
	r.QuietForSec = now.Sub(last).Seconds()

	r.Stalled, r.ProgressStalled, r.Busy, r.BusySilent = false, false, false, false
	if r.State != StateStarting && r.State != StateRunning {
		return r
	}
	lost := now.Sub(r.HeartbeatAt) > LostAfter
	if !lost && r.SupervisorPID > 0 && r.Host == p.Host && p.PIDAlive != nil && !p.PIDAlive(r.SupervisorPID) {
		lost = true
	}
	if lost {
		r.State = StateLost
		return r
	}
	if r.State == StateRunning {
		window := time.Duration(r.StallWindowSec * float64(time.Second))
		if r.Progress != nil && r.Progress.Fraction < 1 {
			r.ProgressStalled = now.Sub(r.Progress.UpdatedAt) > window
			r.Stalled = r.ProgressStalled
		} else {
			// No progress, or the bar is complete and the job is in its
			// tail phase: only output quietness counts.
			r.Stalled = now.Sub(last) > window
		}
		// Quiet but computing is not stuck: without a moving bar, the
		// CPU must have been idle for the whole window too. A bar stuck
		// below 100% stays stalled however busy the CPU is: a hung
		// collective or a busy-wait deadlock spins a core.
		if r.Stalled && !r.ProgressStalled && r.CPUBusyAt != nil && now.Sub(*r.CPUBusyAt) <= window {
			r.Stalled, r.Busy = false, true
			// Busy for a long time without a word: maybe a spinning
			// hang. Flag it for a person; it stays not stalled.
			after := time.Duration(r.BusySilentAfterSec * float64(time.Second))
			r.BusySilent = after > 0 && now.Sub(last) >= after
		}
	}
	return r
}
