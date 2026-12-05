package job

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/parse"
)

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) Add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func newRec(t *testing.T, stall time.Duration) (*Recorder, *Store, *fakeClock, *bytes.Buffer, int) {
	t.Helper()
	st := newStore(t)
	clk := &fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	rec := &Record{Name: "j", Command: []string{"x"}, State: StateStarting, StartedAt: clk.Now(), Host: "h"}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	var eb bytes.Buffer
	r, err := NewRecorder(RecorderOptions{Store: st, Record: rec, StallAfter: stall, Now: clk.Now, ErrLog: &eb})
	if err != nil {
		t.Fatal(err)
	}
	return r, st, clk, &eb, rec.ID
}

func readEvents(t *testing.T, st *Store, id int) []Event {
	t.Helper()
	var evs []Event
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	FollowEvents(ctx, filepath.Join(st.JobDir(id), "events.jsonl"), time.Millisecond, func(e Event) bool {
		evs = append(evs, e)
		return false
	})
	return evs
}

func types(evs []Event) []string {
	var s []string
	for _, e := range evs {
		s = append(s, e.Type)
	}
	return s
}

func count(evs []Event, typ string) int {
	n := 0
	for _, e := range evs {
		if e.Type == typ {
			n++
		}
	}
	return n
}

func tick(n, total int) parse.Tick {
	return parse.Tick{Value: float64(n) / float64(total), N: n, Total: total}
}

func TestRecorderLifecycleSuccess(t *testing.T) {
	r, st, clk, _, id := newRec(t, time.Minute)
	r.Started(42)
	for i := 1; i <= 10; i++ {
		clk.Add(time.Second)
		r.OnTick(tick(i, 10))
	}
	got := r.Finish(Outcome{ExitCode: 0})
	rec, err := st.Read(id)
	if err != nil {
		t.Fatal(err)
	}
	if rec.State != StateSucceeded || rec.PID != 42 || rec.Progress == nil || rec.Progress.Fraction != 1 || rec.Exit.Code != 0 || rec.EndedAt == nil {
		t.Fatalf("bad record: %+v", rec)
	}
	if got.State != StateSucceeded {
		t.Fatalf("returned %v", got.State)
	}
	evs := readEvents(t, st, id)
	if evs[0].Type != "start" || evs[len(evs)-1].Type != "end" || evs[len(evs)-1].State != "succeeded" {
		t.Fatalf("events %v", types(evs))
	}
}

func TestRecorderFailureAfter95(t *testing.T) {
	r, st, clk, _, id := newRec(t, time.Minute)
	r.Started(1)
	for i := 1; i <= 95; i++ {
		clk.Add(time.Second)
		r.OnTick(tick(i, 100))
	}
	r.OnLine("ValueError: x", '\n')
	r.Finish(Outcome{ExitCode: 1})
	rec, _ := st.Read(id)
	if rec.State != StateFailed || rec.Exit.Code != 1 || len(rec.Errors) == 0 || rec.Errors[0].Text != "ValueError: x" || rec.Progress.Fraction != 0.95 {
		t.Fatalf("bad: %+v", rec)
	}
	if count(readEvents(t, st, id), "error") != 1 {
		t.Fatal("want one error event")
	}
}

func TestRecorderStopRequestedIsCanceled(t *testing.T) {
	r, st, _, _, id := newRec(t, time.Minute)
	r.Started(1)
	if err := st.RequestStop(id); err != nil {
		t.Fatal(err)
	}
	r.Finish(Outcome{ExitCode: 143})
	rec, _ := st.Read(id)
	if rec.State != StateCanceled || rec.Exit.Code != 143 {
		t.Fatalf("bad: %+v", rec)
	}
}

func TestRecorderSpawnError(t *testing.T) {
	r, st, _, _, id := newRec(t, time.Minute)
	r.Finish(Outcome{SpawnErr: errors.New(`exec: "nope": not found`)})
	rec, _ := st.Read(id)
	if rec.State != StateFailed || rec.Exit.Code != 254 || rec.Error == "" {
		t.Fatalf("bad: %+v", rec)
	}
}

func TestRecorderThinsProgressEvents(t *testing.T) {
	r, st, clk, _, id := newRec(t, time.Minute)
	r.Started(1)
	for i := 1; i <= 1000; i++ {
		clk.Add(time.Millisecond)
		r.OnTick(parse.Tick{Value: float64(i) * 0.00001, N: i, Total: 1 << 20})
	}
	r.Finish(Outcome{})
	if n := count(readEvents(t, st, id), "progress"); n > 2 || n < 1 {
		t.Fatalf("progress events: %d", n)
	}
}

func TestRecorderStallAndResumeEvents(t *testing.T) {
	r, st, clk, _, id := newRec(t, 2*time.Second)
	r.Started(1)
	r.OnTick(tick(1, 10))
	clk.Add(3 * time.Second)
	r.Flush(false)
	r.Flush(false)
	clk.Add(time.Second)
	r.OnTick(tick(2, 10))
	r.Flush(false)
	defer r.Finish(Outcome{}) // release the job files before TempDir cleanup (Windows)
	evs := readEvents(t, st, id)
	if count(evs, "stall") != 1 || count(evs, "resume") != 1 {
		t.Fatalf("events %v", types(evs))
	}
}

func TestRecorderPendingRedrawCommittedOnFinish(t *testing.T) {
	r, st, _, _, id := newRec(t, time.Minute)
	r.Started(1)
	r.OnLine("50%", '\r')
	r.Finish(Outcome{})
	lines, _ := ReadLog(st.JobDir(id), 0, nil)
	if len(lines) != 1 || lines[0].Text != "50%" {
		t.Fatalf("log: %v", lines)
	}
}

func TestRecorderWriteFailureKeepsGoing(t *testing.T) {
	if os.Geteuid() == 0 || runtimeIsWindows() {
		t.Skip("needs non-root unix")
	}
	r, st, _, eb, id := newRec(t, time.Minute)
	r.Started(1)
	dir := st.JobDir(id)
	os.Chmod(dir, 0o500)
	defer os.Chmod(dir, 0o700)
	for i := 0; i < 100; i++ {
		r.OnLine("line", '\n')
		r.Flush(true)
	}
	r.Finish(Outcome{})
	if n := strings.Count(eb.String(), "job recording failed"); n != 1 {
		t.Fatalf("warnings: %d: %q", n, eb.String())
	}
}

func TestRecorderConcurrent(t *testing.T) {
	r, _, _, _, _ := newRec(t, time.Minute)
	r.Started(1)
	var wg sync.WaitGroup
	for g := 0; g < 2; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				r.OnLine("x", '\n')
				r.OnTick(tick(i+1, 200))
				r.Flush(false)
			}
		}()
	}
	wg.Wait()
	r.Finish(Outcome{})
}

func TestFollowEventsSeesAppends(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	got := make(chan Event, 10)
	done := make(chan error, 1)
	go func() {
		done <- FollowEvents(context.Background(), path, time.Millisecond, func(e Event) bool {
			got <- e
			return e.Type == "c"
		})
	}()
	time.Sleep(10 * time.Millisecond)
	f, _ := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	defer f.Close()
	for _, ty := range []string{"a", "b", "c"} {
		f.WriteString(`{"t":"2026-01-01T00:00:00Z","type":"` + ty + `"}` + "\n")
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout")
	}
	if len(got) != 3 || (<-got).Type != "a" || (<-got).Type != "b" || (<-got).Type != "c" {
		t.Fatal("order")
	}
}

// Per-epoch bars restart from 0 after reaching 100%: every bar must keep
// emitting progress events, not just the first one.
func TestRecorderProgressEventsForEveryBar(t *testing.T) {
	r, st, clk, _, id := newRec(t, time.Minute)
	r.Started(1)
	for bar := 0; bar < 3; bar++ {
		for i := 1; i <= 10; i++ {
			clk.Add(time.Second)
			r.OnTick(tick(i, 10))
		}
	}
	r.Finish(Outcome{})
	var full, total int
	for _, e := range readEvents(t, st, id) {
		if e.Type != "progress" {
			continue
		}
		total++
		if e.Fraction != nil && *e.Fraction == 1 {
			full++
		}
	}
	if full != 3 || total != 30 {
		t.Fatalf("want 30 progress events with 3 at 100%%, got %d with %d at 100%%", total, full)
	}
}

// A reader may mark a job seen while it only looks lost (stale heartbeat);
// the real outcome must still be reported once the supervisor records it.
func TestRecorderFinishClearsSeenMarker(t *testing.T) {
	r, st, _, _, id := newRec(t, time.Minute)
	r.Started(1)
	if err := st.MarkSeen(id); err != nil {
		t.Fatal(err)
	}
	r.Finish(Outcome{ExitCode: 1})
	if st.IsSeen(id) {
		t.Fatal("seen marker survived the recorded end")
	}
}

func TestRecorderUsagePeak(t *testing.T) {
	r, st, clk, _, id := newRec(t, time.Minute)
	defer r.Finish(Outcome{}) // closes the log, so Windows can remove the dir
	r.Started(1)
	r.Usage(clk.Now(), 250, 100)
	r.Usage(clk.Now(), 50, 40)
	r.Flush(true)
	rec, err := st.Read(id)
	if err != nil {
		t.Fatal(err)
	}
	if rec.CPUPercent != 50 || rec.RSSBytes != 40 || rec.RSSPeakBytes != 100 {
		t.Errorf("usage = %v %v %v", rec.CPUPercent, rec.RSSBytes, rec.RSSPeakBytes)
	}
}

func TestRecorderBusySilentEventAndCallbackOnce(t *testing.T) {
	st := newStore(t)
	clk := &fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	rec := &Record{Name: "j", Command: []string{"x"}, State: StateStarting, StartedAt: clk.Now(), Host: "h", BusySilentAfterSec: 5}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	r, err := NewRecorder(RecorderOptions{Store: st, Record: rec, StallAfter: 2 * time.Second, Now: clk.Now, ErrLog: io.Discard,
		OnBusySilent: func(Record) { calls.Add(1) }})
	if err != nil {
		t.Fatal(err)
	}
	r.Started(1)
	for i := 0; i < 10; i++ {
		clk.Add(time.Second)
		r.CPUBusy(clk.Now())
		r.Flush(false)
	}
	r.OnLine("back", '\n') // output: no longer silent
	for i := 0; i < 10; i++ {
		clk.Add(time.Second)
		r.CPUBusy(clk.Now())
		r.Flush(false)
	}
	r.Finish(Outcome{})
	time.Sleep(50 * time.Millisecond)
	evs := readEvents(t, st, rec.ID)
	if count(evs, "busy_silent") != 1 || count(evs, "stall") != 0 {
		t.Errorf("events %v", types(evs))
	}
	if calls.Load() != 1 {
		t.Errorf("OnBusySilent called %d times", calls.Load())
	}
}
