package notify

import (
	"bytes"
	"testing"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

func kinds(c *recChan) []Kind {
	c.mu.Lock()
	defer c.mu.Unlock()
	var k []Kind
	for _, e := range c.got {
		k = append(k, e.Kind)
	}
	return k
}

// The wake fires on the first stall and the end, whatever [notify]
// says, and never after the end.
func TestPlanWakesOnFirstStallAndEnd(t *testing.T) {
	w := &recChan{name: "codex"}
	p := &Plan{Wake: w, Silence: true, On: map[string]bool{}, ErrLog: &bytes.Buffer{}}
	rec := job.Record{ID: 1, State: job.StateRunning}
	p.Stall(rec)
	p.Stall(rec)
	rec.State = job.StateSucceeded
	p.End(rec)
	p.Stall(rec)
	if got := kinds(w); len(got) != 2 || got[0] != KindStall || got[1] != KindEnd {
		t.Errorf("wake got %v, want [stall end]", got)
	}
}

// Stall alerts keep their own cap when a wake is set.
func TestPlanWakeLeavesStallAlerts(t *testing.T) {
	w, c := &recChan{name: "codex"}, &recChan{name: "ntfy"}
	p := &Plan{Wake: w, Configured: []Channel{c}, On: map[string]bool{"stalled": true}, ErrLog: &bytes.Buffer{}}
	for i := 0; i < 5; i++ {
		p.Stall(job.Record{ID: 1, State: job.StateRunning})
	}
	if c.n() != maxStallAlerts || w.n() != 1 {
		t.Errorf("alerts %d (want %d), wakes %d (want 1)", c.n(), maxStallAlerts, w.n())
	}
}
