package job

import (
	"sort"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/parse"
)

const (
	ewmaAlpha     = 0.3
	minSampleGap  = time.Second
	maxIntervals  = 50
	minIntervals  = 5
	stallFactor   = 5
	stallQuantile = 0.9
)

// Tracker turns a stream of parsed ticks into Progress with a smoothed
// rate, ETA and an adaptive stall window. Not safe for concurrent use.
type Tracker struct {
	task string
	cur  *Progress

	// sample anchor: the last sample point rates are measured from.
	anchorT    time.Time
	anchorFrac float64
	anchorN    int

	fracRate    float64
	itemRate    float64
	haveItem    bool
	advSamples  int
	lastAdvance time.Time
	intervals   []time.Duration
}

// NewTracker returns an empty tracker.
func NewTracker() *Tracker { return &Tracker{} }

// StartTask resets progress for a new phase and remembers its label.
func (t *Tracker) StartTask(label string, now time.Time) {
	t.task = label
	t.cur = nil
	t.fracRate, t.itemRate, t.haveItem, t.advSamples = 0, 0, false, 0
	t.lastAdvance = time.Time{}
}

// Observe records a tick and reports whether progress advanced.
func (t *Tracker) Observe(tk parse.Tick, now time.Time) bool {
	hasN := tk.N > 0 && tk.Total > 0
	if t.cur == nil {
		t.cur = &Progress{Fraction: tk.Value, N: tk.N, Total: tk.Total, Unit: tk.Unit,
			Source: tk.Source, Task: t.task, UpdatedAt: now}
		t.anchorT, t.anchorFrac, t.anchorN = now, tk.Value, tk.N
		t.lastAdvance = now
		return true
	}
	c := t.cur
	c.Unit, c.Source, c.Total = tk.Unit, tk.Source, tk.Total

	// countOnly: a bare counter with no total (Value stays 0), e.g. an
	// SDK looping over a generator. Its count is the only progress signal.
	countOnly := tk.Total <= 0 && tk.Value == 0 && c.Fraction == 0
	if tk.Value < c.Fraction || (countOnly && tk.N < c.N) {
		// Progress went backwards (restarted bar): re-baseline.
		c.Fraction, c.N, c.UpdatedAt = tk.Value, tk.N, now
		c.RatePerSec, c.EtaSec = nil, nil
		t.anchorT, t.anchorFrac, t.anchorN = now, tk.Value, tk.N
		t.fracRate, t.itemRate, t.haveItem, t.advSamples = 0, 0, false, 0
		t.lastAdvance = now
		return true
	}
	advanced := tk.Value > c.Fraction || (countOnly && tk.N > c.N)
	c.Fraction, c.N = tk.Value, tk.N
	if !advanced {
		return false
	}
	c.UpdatedAt = now
	if !t.lastAdvance.IsZero() {
		t.intervals = append(t.intervals, now.Sub(t.lastAdvance))
		if len(t.intervals) > maxIntervals {
			t.intervals = t.intervals[len(t.intervals)-maxIntervals:]
		}
	}
	t.lastAdvance = now

	if dt := now.Sub(t.anchorT); dt >= minSampleGap {
		secs := dt.Seconds()
		if df := tk.Value - t.anchorFrac; df > 0 {
			t.fracRate = ewma(t.fracRate, df/secs, t.advSamples == 0)
			if hasN && t.anchorN > 0 && tk.N > t.anchorN {
				t.itemRate = ewma(t.itemRate, float64(tk.N-t.anchorN)/secs, !t.haveItem)
				t.haveItem = true
			}
			t.advSamples++
		}
		t.anchorT, t.anchorFrac, t.anchorN = now, tk.Value, tk.N
	}

	c.RatePerSec, c.EtaSec = nil, nil
	if t.haveItem {
		r := t.itemRate
		c.RatePerSec = &r
	}
	if t.advSamples >= 2 && t.fracRate > 0 {
		eta := (1 - c.Fraction) / t.fracRate
		if eta < 0 {
			eta = 0
		}
		c.EtaSec = &eta
	}
	return true
}

func ewma(prev, sample float64, first bool) float64 {
	if first {
		return sample
	}
	return ewmaAlpha*sample + (1-ewmaAlpha)*prev
}

// Snapshot returns a copy of the current progress, or nil before the
// first tick.
func (t *Tracker) Snapshot() *Progress {
	if t.cur == nil {
		return nil
	}
	p := *t.cur
	if p.RatePerSec != nil {
		v := *p.RatePerSec
		p.RatePerSec = &v
	}
	if p.EtaSec != nil {
		v := *p.EtaSec
		p.EtaSec = &v
	}
	return &p
}

// StallWindow is max(floor, 5 x p90 of recent advancing-tick intervals);
// with fewer than 5 intervals it is floor.
func (t *Tracker) StallWindow(floor time.Duration) time.Duration {
	if len(t.intervals) < minIntervals {
		return floor
	}
	s := append([]time.Duration(nil), t.intervals...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	idx := int(float64(len(s))*stallQuantile+0.5) - 1 // nearest rank
	if idx < 0 {
		idx = 0
	}
	if idx >= len(s) {
		idx = len(s) - 1
	}
	if w := stallFactor * s[idx]; w > floor {
		return w
	}
	return floor
}
