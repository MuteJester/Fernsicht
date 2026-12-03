package job

import (
	"context"
	"testing"
	"time"
)

func fastPoll(t *testing.T) {
	old := PollInterval
	PollInterval = 20 * time.Millisecond
	t.Cleanup(func() { PollInterval = old })
}

func waitStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// mk creates a job record in the store with the given state.
func mk(t *testing.T, s *Store, st State) *Record {
	t.Helper()
	now := time.Now()
	r := &Record{Schema: Schema, Name: "", Label: "x", State: st, StartedAt: now, HeartbeatAt: now.Add(time.Hour), StallWindowSec: 600, Host: "h"}
	if err := s.Create(r); err != nil {
		t.Fatal(err)
	}
	return r
}

var testProbe = Probe{Host: "h", PIDAlive: func(int) bool { return true }}

func finish(t *testing.T, s *Store, r *Record, st State, code int) {
	t.Helper()
	end := time.Now()
	r.State, r.EndedAt, r.Exit = st, &end, &Exit{Code: code}
	if err := s.Write(r); err != nil {
		t.Fatal(err)
	}
}

func TestParseUntil(t *testing.T) {
	ok := map[string]UntilKind{"": UntilAttention, "done": UntilDone, "stalled": UntilStalled, "progress:0.5": UntilProgress, "progress:1": UntilProgress, "match:READY": UntilMatch}
	for in, k := range ok {
		u, err := ParseUntil(in)
		if err != nil || u.Kind != k {
			t.Errorf("%q: %v %v", in, u, err)
		}
	}
	for _, in := range []string{"progress:1.5", "progress:0", "progress:x", "match:(", "match:", "bogus"} {
		if _, err := ParseUntil(in); err == nil {
			t.Errorf("%q: want error", in)
		}
	}
}

func TestWaitReturnsOnFailure(t *testing.T) {
	fastPoll(t)
	s := waitStore(t)
	r := mk(t, s, StateRunning)
	go func() { time.Sleep(300 * time.Millisecond); finish(t, s, r, StateFailed, 3) }()
	start := time.Now()
	res, err := Wait(t.Context(), s, []int{r.ID}, Until{}, false, 5*time.Second, testProbe)
	if err != nil || res.Code != 1 || time.Since(start) > time.Second {
		t.Fatalf("%v %+v %v", err, res, time.Since(start))
	}
}

func TestWaitAlreadyFinished(t *testing.T) {
	s := waitStore(t)
	r := mk(t, s, StateRunning)
	finish(t, s, r, StateSucceeded, 0)
	start := time.Now()
	res, err := Wait(t.Context(), s, []int{r.ID}, Until{}, false, time.Minute, testProbe)
	if err != nil || res.Code != 0 || time.Since(start) > PollInterval {
		t.Fatalf("%v %+v %v", err, res, time.Since(start))
	}
}

func TestWaitUnknownJob(t *testing.T) {
	s := waitStore(t)
	if _, err := Wait(t.Context(), s, []int{99}, Until{}, false, time.Minute, testProbe); err == nil {
		t.Fatal("want error")
	}
}

func TestWaitTimeoutStillRunning(t *testing.T) {
	fastPoll(t)
	s := waitStore(t)
	r := mk(t, s, StateRunning)
	res, err := Wait(t.Context(), s, []int{r.ID}, Until{}, false, 300*time.Millisecond, testProbe)
	if err != nil || res.Code != 4 || res.Records[0].State != StateRunning {
		t.Fatalf("%v %+v", err, res)
	}
}

func stalledRec(t *testing.T, s *Store) *Record {
	r := mk(t, s, StateRunning)
	r.StallWindowSec = 1
	r.Progress = &Progress{Fraction: 0.1, UpdatedAt: time.Now().Add(-5 * time.Second)}
	if err := s.Write(r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestWaitDefaultStopsOnStall(t *testing.T) {
	fastPoll(t)
	s := waitStore(t)
	r := stalledRec(t, s)
	res, err := Wait(t.Context(), s, []int{r.ID}, Until{}, false, 2*time.Second, testProbe)
	if err != nil || res.Code != 3 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestWaitDoneIgnoresStall(t *testing.T) {
	fastPoll(t)
	s := waitStore(t)
	r := stalledRec(t, s)
	res, err := Wait(t.Context(), s, []int{r.ID}, Until{Kind: UntilDone}, false, 300*time.Millisecond, testProbe)
	if err != nil || res.Code != 4 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestWaitProgressThreshold(t *testing.T) {
	fastPoll(t)
	s := waitStore(t)
	r := mk(t, s, StateRunning)
	r.Progress = &Progress{Fraction: 0.2, UpdatedAt: time.Now()}
	_ = s.Write(r)
	go func() {
		time.Sleep(150 * time.Millisecond)
		r.Progress = &Progress{Fraction: 0.6, UpdatedAt: time.Now()}
		_ = s.Write(r)
	}()
	res, err := Wait(t.Context(), s, []int{r.ID}, Until{Kind: UntilProgress, Fraction: 0.5}, false, 3*time.Second, testProbe)
	if err != nil || res.Code != 5 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestWaitAllPrecedence(t *testing.T) {
	fastPoll(t)
	s := waitStore(t)
	a, b := mk(t, s, StateRunning), mk(t, s, StateRunning)
	finish(t, s, a, StateSucceeded, 0)
	finish(t, s, b, StateFailed, 1)
	res, err := Wait(t.Context(), s, []int{a.ID, b.ID}, Until{}, true, time.Second, testProbe)
	if err != nil || res.Code != 1 || len(res.Records) != 2 {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestWaitAnyReturnsTriggeringJob(t *testing.T) {
	fastPoll(t)
	s := waitStore(t)
	a, b := mk(t, s, StateRunning), mk(t, s, StateRunning)
	finish(t, s, b, StateSucceeded, 0)
	res, err := Wait(t.Context(), s, []int{a.ID, b.ID}, Until{}, false, time.Second, testProbe)
	if err != nil || res.Code != 0 || len(res.Records) != 1 || res.Records[0].ID != b.ID {
		t.Fatalf("%v %+v", err, res)
	}
}

func TestWaitMarksSeen(t *testing.T) {
	s := waitStore(t)
	r := mk(t, s, StateRunning)
	finish(t, s, r, StateSucceeded, 0)
	if _, err := Wait(t.Context(), s, []int{r.ID}, Until{}, false, time.Second, testProbe); err != nil {
		t.Fatal(err)
	}
	if !s.IsSeen(r.ID) {
		t.Fatal("not seen")
	}
}

func TestCodeFor(t *testing.T) {
	cases := map[State]int{StateSucceeded: 0, StateFailed: 1, StateCanceled: 2, StateLost: 2}
	for st, want := range cases {
		if got := CodeFor(Record{State: st, Exit: &Exit{Code: 254}}); got != want {
			t.Errorf("%s: %d", st, got)
		}
	}
}

func TestWaitMatchOnlyLinesAfterCall(t *testing.T) {
	fastPoll(t)
	s := waitStore(t)
	r := mk(t, s, StateRunning) // record LogLines stays 0 (stale)
	w, err := NewLogWriter(s.JobDir(r.ID), DefaultLogCap)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	w.Feed("Epoch 2 done", '\n')
	u, _ := ParseUntil("match:Epoch 2")

	res, err := Wait(t.Context(), s, []int{r.ID}, u, false, 300*time.Millisecond, testProbe)
	if err != nil || res.Code != 4 {
		t.Fatalf("pre-existing line matched: %v %+v", err, res)
	}
	go func() { time.Sleep(100 * time.Millisecond); w.Feed("Epoch 2 again", '\n') }()
	res, err = Wait(t.Context(), s, []int{r.ID}, u, false, 3*time.Second, testProbe)
	if err != nil || res.Code != 5 {
		t.Fatalf("new line did not match: %v %+v", err, res)
	}
}

func TestWaitRecordsMirrorMarkers(t *testing.T) {
	st := newStore(t)
	now := time.Now()
	end := now
	rec := &Record{Name: "j", State: StateSucceeded, StartedAt: now, EndedAt: &end, Exit: &Exit{}}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	_ = st.MarkSeen(rec.ID)
	_ = st.RequestStop(rec.ID)
	res, err := Wait(context.Background(), st, []int{rec.ID}, Until{}, false, time.Second, Probe{})
	if err != nil {
		t.Fatal(err)
	}
	if r := res.Records[0]; !r.Seen || !r.StopRequested {
		t.Fatalf("seen=%v stop_requested=%v", r.Seen, r.StopRequested)
	}
}
