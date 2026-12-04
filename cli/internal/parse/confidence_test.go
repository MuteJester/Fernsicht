package parse

import (
	"testing"
	"time"
)

func mkConf(threshold int, window, unlock time.Duration) *Confidence {
	return NewConfidence(ConfidenceConfig{
		Threshold:   threshold,
		Window:      window,
		UnlockAfter: unlock,
	})
}

func TestConfidence_SingleMatchDoesNotLock(t *testing.T) {
	c := mkConf(2, 5*time.Second, 30*time.Second)
	now := time.Unix(0, 0)
	if c.Match("tqdm", Tick{}, now) {
		t.Error("first match should NOT tick (threshold=2)")
	}
	if c.Active() != "" {
		t.Errorf("active should be empty after single match; got %q", c.Active())
	}
}

func TestConfidence_TwoMatchesLockIn(t *testing.T) {
	c := mkConf(2, 5*time.Second, 30*time.Second)
	now := time.Unix(0, 0)
	c.Match("tqdm", Tick{}, now)
	if !c.Match("tqdm", Tick{}, now.Add(time.Second)) {
		t.Error("second match within window should tick")
	}
	if c.Active() != "tqdm" {
		t.Errorf("expected tqdm active; got %q", c.Active())
	}
}

func TestConfidence_OtherParserSuppressedAfterLock(t *testing.T) {
	c := mkConf(2, 5*time.Second, 30*time.Second)
	now := time.Unix(0, 0)
	c.Match("tqdm", Tick{}, now)
	c.Match("tqdm", Tick{}, now.Add(time.Second))
	if c.Match("bare-percent", Tick{}, now.Add(2*time.Second)) {
		t.Error("non-active parser should be suppressed after lock")
	}
}

func TestConfidence_FalsePositiveRejected(t *testing.T) {
	// Single Make-style line `[1/2] Compiling foo.o` should NOT tick.
	c := mkConf(2, 5*time.Second, 30*time.Second)
	if c.Match("fraction-bracket", Tick{}, time.Unix(0, 0)) {
		t.Error("single fraction-bracket match should not tick")
	}
}

func TestConfidence_StaleMatchesFallOutOfWindow(t *testing.T) {
	c := mkConf(2, 1*time.Second, 30*time.Second)
	now := time.Unix(0, 0)
	c.Match("tqdm", Tick{}, now)
	// Second match 2s later — first has fallen out of the 1s window.
	if c.Match("tqdm", Tick{}, now.Add(2*time.Second)) {
		t.Error("second match outside window should NOT lock (only 1 in window)")
	}
}

func TestConfidence_ActiveSurvivesSilence(t *testing.T) {
	c := mkConf(2, 5*time.Second, 30*time.Second)
	t0 := time.Unix(0, 0)
	fo := "fraction-of"
	c.Match(fo, Tick{N: 1, Total: 20}, t0)
	c.Match(fo, Tick{N: 2, Total: 20}, t0.Add(time.Second))
	if !c.Match(fo, Tick{N: 3, Total: 20}, t0.Add(5*time.Minute)) {
		t.Error("the active parser must keep ticking after a long silence")
	}
	if c.Active() != fo {
		t.Errorf("active = %q, want %q", c.Active(), fo)
	}
}

func TestConfidence_OtherParserTakesOverAfterSilence(t *testing.T) {
	c := mkConf(2, 5*time.Second, 30*time.Second)
	t0 := time.Unix(0, 0)
	c.Match("fraction-of", Tick{N: 1, Total: 20}, t0)
	c.Match("fraction-of", Tick{N: 2, Total: 20}, t0.Add(time.Second))
	if c.Match("fraction-bracket", Tick{N: 1, Total: 9}, t0.Add(10*time.Second)) {
		t.Error("another parser must stay swallowed while the active one is recent")
	}
	c.Match("fraction-bracket", Tick{N: 2, Total: 9}, t0.Add(32*time.Second))
	if !c.Match("fraction-bracket", Tick{N: 3, Total: 9}, t0.Add(33*time.Second)) {
		t.Error("after UnlockAfter of silence another parser may lock")
	}
	if c.Active() != "fraction-bracket" {
		t.Errorf("active = %q, want fraction-bracket", c.Active())
	}
}

func TestConfidence_SlowInconsistentDoesNotLock(t *testing.T) {
	c := NewConfidence(ConfidenceConfig{})
	t0 := time.Unix(0, 0)
	c.Match("fraction-of", Tick{N: 3, Total: 10}, t0)
	if c.Match("fraction-of", Tick{N: 200, Total: 5000}, t0.Add(40*time.Second)) {
		t.Error("counters with different totals must not lock")
	}
}

func TestConfidence_RealWorldFalsePositiveCorpus(t *testing.T) {
	// Send the false-positives corpus through registry+confidence;
	// expect ZERO ticks.
	lines := loadCorpus(t, "false_positives.txt")
	r := NewRegistry()
	for _, gap := range []time.Duration{time.Second, time.Minute} {
		c := NewConfidence(ConfidenceConfig{}) // the production config, slow rule included
		now := time.Unix(0, 0)
		ticks := 0
		for i, line := range lines {
			if tk, name, ok := r.MatchFirst(line); ok {
				if c.Match(name, tk, now.Add(time.Duration(i)*gap)) {
					ticks++
				}
			}
		}
		if ticks > 0 {
			t.Errorf("false-positive corpus at %v spacing produced %d ticks (expected 0)", gap, ticks)
		}
	}
}

func TestConfidence_TqdmCorpusLocksAndTicks(t *testing.T) {
	// A run of 7 real tqdm lines should lock in early and tick on
	// every subsequent line.
	lines := loadCorpus(t, "tqdm_outputs.txt")
	r := NewRegistry()
	c := mkConf(2, 5*time.Second, 30*time.Second)
	now := time.Unix(0, 0)
	ticks := 0
	for i, line := range lines {
		if _, name, ok := r.MatchFirst(line); ok {
			ts := now.Add(time.Duration(i) * 100 * time.Millisecond)
			if c.Match(name, Tick{}, ts) {
				ticks++
			}
		}
	}
	// We expect at least N-1 ticks (first match warms up the counter).
	if ticks < len(lines)-1 {
		t.Errorf("tqdm corpus produced %d ticks of %d lines (expected >= %d)",
			ticks, len(lines), len(lines)-1)
	}
	if c.Active() != "tqdm" {
		t.Errorf("expected tqdm active after corpus; got %q", c.Active())
	}
}

func TestConfidence_LocksSlowConsistentCounter(t *testing.T) {
	c := NewConfidence(ConfidenceConfig{})
	t0 := time.Unix(0, 0)
	got := []bool{
		c.Match("fraction-of", Tick{N: 1, Total: 20}, t0),
		c.Match("fraction-of", Tick{N: 2, Total: 20}, t0.Add(12*time.Second)),
		c.Match("fraction-of", Tick{N: 3, Total: 20}, t0.Add(24*time.Second)),
	}
	if got[0] || got[1] || !got[2] {
		t.Errorf("slow locking = %v, want [false false true]", got)
	}
}

func TestConfidence_SlowTwoMatchesDoNotLock(t *testing.T) {
	c := NewConfidence(ConfidenceConfig{})
	t0 := time.Unix(0, 0)
	c.Match("fraction-of", Tick{N: 1, Total: 3}, t0)
	if c.Match("fraction-of", Tick{N: 2, Total: 3}, t0.Add(2*time.Minute)) {
		t.Error("attempt 1 of 3 / attempt 2 of 3 must not lock")
	}
}

func TestConfidence_SlowNonIncreasingDoesNotLock(t *testing.T) {
	c := NewConfidence(ConfidenceConfig{})
	t0 := time.Unix(0, 0)
	c.Match("fraction-of", Tick{N: 4, Total: 20}, t0)
	c.Match("fraction-of", Tick{N: 5, Total: 20}, t0.Add(12*time.Second))
	if c.Match("fraction-of", Tick{N: 5, Total: 20}, t0.Add(24*time.Second)) {
		t.Error("a repeated count must not lock")
	}
}

func TestConfidence_SlowWindowExpires(t *testing.T) {
	c := NewConfidence(ConfidenceConfig{})
	t0 := time.Unix(0, 0)
	c.Match("fraction-of", Tick{N: 1, Total: 20}, t0)
	c.Match("fraction-of", Tick{N: 2, Total: 20}, t0.Add(6*time.Minute))
	if c.Match("fraction-of", Tick{N: 3, Total: 20}, t0.Add(11*time.Minute)) {
		t.Error("matches spread over more than SlowWindow must not lock")
	}
}

func TestConfidence_BarePercentNeverSlowLocks(t *testing.T) {
	c := NewConfidence(ConfidenceConfig{})
	t0 := time.Unix(0, 0)
	for i, v := range []float64{0.41, 0.42, 0.43, 0.44, 0.45} {
		if c.Match("bare-percent", Tick{Value: v}, t0.Add(time.Duration(i)*time.Minute)) {
			t.Fatalf("disk usage %v%% locked bare-percent", v*100)
		}
	}
}

func TestConfidence_SideMetricDoesNotTakeOver(t *testing.T) {
	c := NewConfidence(ConfidenceConfig{})
	t0 := time.Unix(0, 0)
	c.Match("fraction-of", Tick{N: 1, Total: 10}, t0)
	c.Match("fraction-of", Tick{N: 2, Total: 10}, t0.Add(time.Second))
	for i := 0; i < 4; i++ { // val acc 71%, 73%, ... between epoch lines 2 min apart
		at := t0.Add(time.Duration(i+1) * 2 * time.Minute)
		if c.Match("bare-percent", Tick{Value: 0.71 + 0.02*float64(i)}, at.Add(-time.Minute)) {
			t.Fatalf("side metric %d ticked", i)
		}
		if !c.Match("fraction-of", Tick{N: 3 + i, Total: 10}, at) {
			t.Fatalf("epoch %d did not tick", 3+i)
		}
	}
	if c.Active() != "fraction-of" {
		t.Errorf("active = %q", c.Active())
	}
}

func TestConfidence_LockedIgnoresOtherTotal(t *testing.T) {
	c := NewConfidence(ConfidenceConfig{})
	t0 := time.Unix(0, 0)
	c.Match("fraction-of", Tick{N: 19, Total: 20}, t0)
	c.Match("fraction-of", Tick{N: 20, Total: 20}, t0.Add(time.Second))
	if c.Match("fraction-of", Tick{N: 1, Total: 3}, t0.Add(5*time.Minute)) {
		t.Error("retry 1 of 3 must not move a 20-step counter")
	}
}
