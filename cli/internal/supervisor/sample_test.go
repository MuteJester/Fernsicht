package supervisor

import (
	"bytes"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCPU returns the next value of seq on each call (repeating the
// last one), or err.
type fakeCPU struct {
	mu  sync.Mutex
	seq []time.Duration
	err error
	n   int
}

func (f *fakeCPU) tree(int) (time.Duration, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, 0, f.err
	}
	i := f.n
	if i >= len(f.seq) {
		i = len(f.seq) - 1
	}
	f.n++
	return f.seq[i], 4096, nil
}

// runSampler runs sampleCPU for d and returns the busy marks and the
// warnings it wrote.
func runSampler(t *testing.T, f *fakeCPU, d time.Duration) (marks int, warn string) {
	marks, _, _, warn = runSamplerUsage(t, f, d)
	return marks, warn
}

// runSamplerUsage also returns the last usage report.
func runSamplerUsage(t *testing.T, f *fakeCPU, d time.Duration) (marks int, pct float64, rss int64, warn string) {
	t.Helper()
	var mu sync.Mutex
	var log bytes.Buffer
	done, pids := make(chan struct{}), make(chan int, 1)
	pids <- 42
	finished := make(chan struct{})
	go func() {
		sampleCPU(done, pids, f.tree, func(time.Time) { mu.Lock(); marks++; mu.Unlock() },
			func(_ time.Time, p float64, r int64) { mu.Lock(); pct, rss = p, r; mu.Unlock() }, 20*time.Millisecond, &log)
		close(finished)
	}()
	time.Sleep(d)
	close(done)
	<-finished
	mu.Lock()
	defer mu.Unlock()
	return marks, pct, rss, log.String()
}

func TestSampleCPUMarksBusy(t *testing.T) {
	var seq []time.Duration
	for i := 0; i < 100; i++ {
		seq = append(seq, time.Duration(i)*20*time.Millisecond) // one full core
	}
	if marks, _ := runSampler(t, &fakeCPU{seq: seq}, 200*time.Millisecond); marks == 0 {
		t.Error("a full core was never marked busy")
	}
}

func TestSampleCPUIdleAndDropNeverMark(t *testing.T) {
	// Idle, then the counter falls (a busy child exited): no mark.
	seq := []time.Duration{time.Second, time.Second, time.Second, 0, 0, 0}
	if marks, warn := runSampler(t, &fakeCPU{seq: seq}, 200*time.Millisecond); marks != 0 || warn != "" {
		t.Errorf("marks %d, warn %q", marks, warn)
	}
}

func TestSampleCPUStopsOnError(t *testing.T) {
	marks, warn := runSampler(t, &fakeCPU{err: errors.New("no /proc")}, 100*time.Millisecond)
	if marks != 0 || strings.Count(warn, "[fernsicht] warn:") != 1 || !strings.Contains(warn, "no /proc") {
		t.Errorf("marks %d, warn %q", marks, warn)
	}
}

func TestSampleCPUReportsUsage(t *testing.T) {
	var seq []time.Duration
	for i := 0; i < 100; i++ {
		seq = append(seq, time.Duration(i)*20*time.Millisecond)
	}
	_, pct, rss, _ := runSamplerUsage(t, &fakeCPU{seq: seq}, 200*time.Millisecond)
	if pct < 50 || pct > 200 || rss != 4096 {
		t.Errorf("usage %.0f%% %d bytes, want about 100%% and 4096", pct, rss)
	}
}
