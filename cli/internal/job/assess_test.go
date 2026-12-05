package job

import (
	"testing"
	"time"
)

func runningRec(now time.Time) Record {
	return Record{
		State: StateRunning, Host: "h", SupervisorPID: 42,
		StartedAt: now.Add(-time.Hour), HeartbeatAt: now.Add(-time.Second),
		StallWindowSec: 600,
	}
}

func probe(alive bool) Probe { return Probe{Host: "h", PIDAlive: func(int) bool { return alive }} }

func TestAssessLostByDeadPID(t *testing.T) {
	now := t0
	if got := Assess(runningRec(now), now, probe(false)); got.State != StateLost {
		t.Errorf("state=%v", got.State)
	}
	if got := Assess(runningRec(now), now, probe(true)); got.State != StateRunning {
		t.Errorf("alive state=%v", got.State)
	}
}

func TestAssessSkipsPIDCheckWhenUnknown(t *testing.T) {
	now := t0
	r := runningRec(now)
	r.SupervisorPID = 0
	if got := Assess(r, now, probe(false)); got.State != StateRunning {
		t.Errorf("state=%v", got.State)
	}
	r.HeartbeatAt = now.Add(-3 * time.Minute)
	if got := Assess(r, now, probe(false)); got.State != StateLost {
		t.Errorf("heartbeat should still apply, state=%v", got.State)
	}
}

func TestAssessLostByHeartbeat(t *testing.T) {
	now := t0
	r := runningRec(now)
	r.Host = "other"
	r.HeartbeatAt = now.Add(-3 * time.Minute)
	if got := Assess(r, now, probe(false)); got.State != StateLost {
		t.Errorf("state=%v", got.State)
	}
	r.HeartbeatAt = now.Add(-time.Minute)
	if got := Assess(r, now, probe(false)); got.State != StateRunning {
		t.Errorf("state=%v", got.State)
	}
}

func TestAssessStalledWithProgress(t *testing.T) {
	now := t0
	r := runningRec(now)
	r.Progress = &Progress{UpdatedAt: now.Add(-11 * time.Minute)}
	got := Assess(r, now, probe(true))
	if !got.Stalled || !got.ProgressStalled {
		t.Errorf("%+v", got)
	}
	if r.Stalled || r.Progress.UpdatedAt.IsZero() {
		t.Error("input mutated")
	}
}

func TestAssessStalledWithoutProgress(t *testing.T) {
	now := t0
	r := runningRec(now)
	lo := now.Add(-11 * time.Minute)
	r.LastOutputAt = &lo
	got := Assess(r, now, probe(true))
	if !got.Stalled || got.ProgressStalled {
		t.Errorf("stalled=%v pstalled=%v", got.Stalled, got.ProgressStalled)
	}
	if got.QuietForSec != 660 {
		t.Errorf("quiet=%v", got.QuietForSec)
	}
}

func TestAssessTerminalNeverStalled(t *testing.T) {
	now := t0
	r := runningRec(now)
	r.State = StateSucceeded
	end := now.Add(-30 * time.Minute)
	r.EndedAt = &end
	r.Progress = &Progress{UpdatedAt: now.Add(-time.Hour)}
	r.HeartbeatAt = now.Add(-time.Hour)
	got := Assess(r, now, probe(false))
	if got.Stalled || got.ProgressStalled || got.State != StateSucceeded {
		t.Errorf("%+v", got)
	}
	if got.ElapsedSec != 1800 {
		t.Errorf("elapsed=%v", got.ElapsedSec)
	}
}

// A bar at 100% followed by steady output (e.g. "writing shard") is not
// stalled: once progress is complete only output quietness counts.
func TestAssessCompleteProgressUsesOutputQuiet(t *testing.T) {
	now := t0
	r := runningRec(now)
	r.Progress = &Progress{Fraction: 1, UpdatedAt: now.Add(-11 * time.Minute)}
	lo := now.Add(-5 * time.Second)
	r.LastOutputAt = &lo
	if got := Assess(r, now, probe(true)); got.Stalled || got.ProgressStalled {
		t.Fatalf("still printing at 100%%: stalled=%v pstalled=%v", got.Stalled, got.ProgressStalled)
	}
	lo = now.Add(-11 * time.Minute)
	r.LastOutputAt = &lo
	if got := Assess(r, now, probe(true)); !got.Stalled || got.ProgressStalled {
		t.Fatalf("quiet at 100%%: stalled=%v pstalled=%v", got.Stalled, got.ProgressStalled)
	}
}

// A job quiet past the window but still using CPU is busy, not stalled.
func TestAssessQuietButBusyIsNotStalled(t *testing.T) {
	now := t0
	r := runningRec(now)
	lo := now.Add(-11 * time.Minute)
	r.LastOutputAt = &lo
	busy := now.Add(-time.Second)
	r.CPUBusyAt = &busy
	got := Assess(r, now, probe(true))
	if got.Stalled || got.ProgressStalled || !got.Busy {
		t.Errorf("stalled=%v pstalled=%v busy=%v", got.Stalled, got.ProgressStalled, got.Busy)
	}
}

func TestAssessQuietAndIdleIsStalled(t *testing.T) {
	now := t0
	r := runningRec(now)
	lo := now.Add(-11 * time.Minute)
	r.LastOutputAt = &lo
	busy := now.Add(-20 * time.Minute)
	r.CPUBusyAt = &busy
	got := Assess(r, now, probe(true))
	if !got.Stalled || got.Busy {
		t.Errorf("stalled=%v busy=%v", got.Stalled, got.Busy)
	}
}

// Busy only matters once the job is quiet past its window.
func TestAssessBusyNeedsQuiet(t *testing.T) {
	now := t0
	r := runningRec(now)
	r.Progress = &Progress{UpdatedAt: now.Add(-time.Minute)}
	busy := now
	r.CPUBusyAt = &busy
	if got := Assess(r, now, probe(true)); got.Busy || got.Stalled {
		t.Errorf("busy=%v stalled=%v", got.Busy, got.Stalled)
	}
}

// A progress bar stuck below 100% is stalled even while the CPU spins:
// a hung collective (NCCL) or a busy-wait deadlock burns a core.
func TestAssessStuckBarIsStalledEvenIfBusy(t *testing.T) {
	now := t0
	r := runningRec(now)
	r.Progress = &Progress{Fraction: 0.4, UpdatedAt: now.Add(-11 * time.Minute)}
	busy := now
	r.CPUBusyAt = &busy
	got := Assess(r, now, probe(true))
	if !got.Stalled || !got.ProgressStalled || got.Busy {
		t.Errorf("stalled=%v pstalled=%v busy=%v", got.Stalled, got.ProgressStalled, got.Busy)
	}
}

// A complete bar in a silent tail phase (evaluation) that computes is busy.
func TestAssessCompleteBarBusyTail(t *testing.T) {
	now := t0
	r := runningRec(now)
	r.Progress = &Progress{Fraction: 1, UpdatedAt: now.Add(-time.Hour)}
	lo := now.Add(-11 * time.Minute)
	r.LastOutputAt = &lo
	busy := now
	r.CPUBusyAt = &busy
	if got := Assess(r, now, probe(true)); got.Stalled || !got.Busy {
		t.Errorf("stalled=%v busy=%v", got.Stalled, got.Busy)
	}
}

func TestAssessBusySilentAfterItsWindow(t *testing.T) {
	now := t0
	for _, c := range []struct {
		quiet, after time.Duration
		want         bool
	}{
		{61 * time.Minute, time.Hour, true},
		{30 * time.Minute, time.Hour, false},
		{61 * time.Minute, 0, false}, // 0 turns the warning off
	} {
		r := runningRec(now)
		lo := now.Add(-c.quiet)
		r.LastOutputAt = &lo
		busy := now.Add(-time.Second)
		r.CPUBusyAt = &busy
		r.BusySilentAfterSec = c.after.Seconds()
		got := Assess(r, now, probe(true))
		if got.BusySilent != c.want || got.Stalled || !got.Busy {
			t.Errorf("quiet %s after %s: busy_silent=%v stalled=%v busy=%v", c.quiet, c.after, got.BusySilent, got.Stalled, got.Busy)
		}
	}
}

func TestAssessIdleQuietJobIsStalledNotBusySilent(t *testing.T) {
	now := t0
	r := runningRec(now)
	lo := now.Add(-2 * time.Hour)
	r.LastOutputAt = &lo
	r.BusySilentAfterSec = 3600
	got := Assess(r, now, probe(true))
	if !got.Stalled || got.BusySilent {
		t.Errorf("stalled=%v busy_silent=%v", got.Stalled, got.BusySilent)
	}
}
