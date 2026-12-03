package job

import (
	"math"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/parse"
)

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func TestTrackerRateAndETA(t *testing.T) {
	tr := NewTracker()
	for n := 0; n <= 100; n++ {
		tr.Observe(parse.Tick{Value: float64(n) / 1000, N: n, Total: 1000}, t0.Add(time.Duration(n)*time.Second))
	}
	p := tr.Snapshot()
	if p == nil || p.RatePerSec == nil || p.EtaSec == nil {
		t.Fatalf("snapshot=%+v", p)
	}
	if math.Abs(*p.RatePerSec-1.0) > 0.05 {
		t.Errorf("rate=%v", *p.RatePerSec)
	}
	if math.Abs(*p.EtaSec-900) > 50 {
		t.Errorf("eta=%v", *p.EtaSec)
	}
}

func TestTrackerFractionOnlyETA(t *testing.T) {
	tr := NewTracker()
	for i, v := range []float64{0.1, 0.2, 0.3} {
		tr.Observe(parse.Tick{Value: v}, t0.Add(time.Duration(i)*10*time.Second))
	}
	p := tr.Snapshot()
	if p.RatePerSec != nil {
		t.Errorf("rate should be nil")
	}
	if p.EtaSec == nil || math.Abs(*p.EtaSec-70) > 5 {
		t.Errorf("eta=%v", p.EtaSec)
	}
}

func TestTrackerNoAdvanceKeepsUpdatedAt(t *testing.T) {
	tr := NewTracker()
	tk := parse.Tick{Value: 0.5, N: 5, Total: 10}
	if !tr.Observe(tk, t0) {
		t.Fatal("first should advance")
	}
	if tr.Observe(tk, t0.Add(60*time.Second)) {
		t.Fatal("identical tick should not advance")
	}
	if !tr.Snapshot().UpdatedAt.Equal(t0) {
		t.Errorf("UpdatedAt=%v", tr.Snapshot().UpdatedAt)
	}
}

func TestTrackerStartTaskResets(t *testing.T) {
	tr := NewTracker()
	tr.Observe(parse.Tick{Value: 0.5}, t0)
	tr.StartTask("phase 2", t0.Add(time.Second))
	if tr.Snapshot() != nil {
		t.Fatal("expected nil after StartTask")
	}
	tr.Observe(parse.Tick{Value: 0.1}, t0.Add(2*time.Second))
	if p := tr.Snapshot(); p == nil || p.Task != "phase 2" {
		t.Fatalf("snapshot=%+v", p)
	}
}

func TestStallWindowAdaptive(t *testing.T) {
	tr := NewTracker()
	for i := 0; i <= 10; i++ {
		tr.Observe(parse.Tick{Value: float64(i+1) / 100}, t0.Add(time.Duration(i)*5*time.Minute))
	}
	if got := tr.StallWindow(10 * time.Minute); got != 25*time.Minute {
		t.Errorf("slow got %v", got)
	}
	tr = NewTracker()
	for i := 0; i <= 10; i++ {
		tr.Observe(parse.Tick{Value: float64(i+1) / 100}, t0.Add(time.Duration(i)*time.Second))
	}
	if got := tr.StallWindow(10 * time.Minute); got != 10*time.Minute {
		t.Errorf("fast got %v", got)
	}
	if got := NewTracker().StallWindow(time.Minute); got != time.Minute {
		t.Errorf("empty got %v", got)
	}
}

// A counter with no known total (an SDK looping over a generator) has
// Value 0 forever; a rising count must still count as progress, or the
// job is reported stalled while it advances.
func TestTrackerCountOnlyAdvances(t *testing.T) {
	tr := NewTracker()
	tr.Observe(parse.Tick{N: 5, Unit: "it"}, t0)
	if !tr.Observe(parse.Tick{N: 10, Unit: "it"}, t0.Add(60*time.Second)) {
		t.Fatal("a rising count without total should advance")
	}
	if p := tr.Snapshot(); !p.UpdatedAt.Equal(t0.Add(60*time.Second)) || p.N != 10 {
		t.Errorf("snapshot %+v", p)
	}
	if tr.Observe(parse.Tick{N: 10, Unit: "it"}, t0.Add(120*time.Second)) {
		t.Error("same count should not advance")
	}
}
