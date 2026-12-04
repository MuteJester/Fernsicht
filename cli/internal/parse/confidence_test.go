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

func TestConfidence_LocksSlowConsistentCounter(t *testing.T) {
	c := NewConfidence(ConfidenceConfig{})
	t0 := time.Unix(0, 0)
	if c.Match("fraction-of", Tick{N: 1, Total: 20}, t0) {
		t.Error("first match must not tick")
	}
	if !c.Match("fraction-of", Tick{N: 2, Total: 20}, t0.Add(12*time.Second)) {
		t.Error("two consistent matches 12s apart must lock")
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

func TestConfidence_SlowNonIncreasingDoesNotLock(t *testing.T) {
	c := NewConfidence(ConfidenceConfig{})
	t0 := time.Unix(0, 0)
	c.Match("fraction-of", Tick{N: 5, Total: 20}, t0)
	if c.Match("fraction-of", Tick{N: 5, Total: 20}, t0.Add(12*time.Second)) {
		t.Error("a repeated count must not lock")
	}
}

func TestConfidence_SlowBarePercentNeedsThree(t *testing.T) {
	c := NewConfidence(ConfidenceConfig{})
	t0 := time.Unix(0, 0)
	got := []bool{
		c.Match("bare-percent", Tick{Value: 0.10}, t0),
		c.Match("bare-percent", Tick{Value: 0.20}, t0.Add(time.Minute)),
		c.Match("bare-percent", Tick{Value: 0.30}, t0.Add(2*time.Minute)),
	}
	if got[0] || got[1] || !got[2] {
		t.Errorf("bare-percent slow locking = %v, want [false false true]", got)
	}
}

func TestConfidence_SlowWindowExpires(t *testing.T) {
	c := NewConfidence(ConfidenceConfig{})
	t0 := time.Unix(0, 0)
	c.Match("fraction-of", Tick{N: 1, Total: 20}, t0)
	if c.Match("fraction-of", Tick{N: 2, Total: 20}, t0.Add(11*time.Minute)) {
		t.Error("a match older than SlowWindow must not count")
	}
}

func TestConfidence_RealWorldFalsePositiveCorpus(t *testing.T) {
	// Send the false-positives corpus through registry+confidence;
	// expect ZERO ticks.
	lines := loadCorpus(t, "false_positives.txt")
	r := NewRegistry()
	c := mkConf(2, 5*time.Second, 30*time.Second)
	now := time.Unix(0, 0)
	ticks := 0
	for i, line := range lines {
		if _, name, ok := r.MatchFirst(line); ok {
			t := now.Add(time.Duration(i) * time.Second)
			if c.Match(name, Tick{}, t) {
				ticks++
			}
		}
	}
	if ticks > 0 {
		t.Errorf("false-positive corpus produced %d ticks (expected 0)", ticks)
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
