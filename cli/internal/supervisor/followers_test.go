package supervisor

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/card"
	"github.com/MuteJester/fernsicht/cli/internal/job"
	"github.com/MuteJester/fernsicht/cli/internal/notify"
)

type sent struct {
	who  string
	kind notify.Kind
	msg  string
}

type fakeSend struct {
	mu    sync.Mutex
	got   []sent
	sleep time.Duration
}

func (f *fakeSend) send(ctx context.Context, fl card.Follower, e notify.Event) error {
	time.Sleep(f.sleep)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, sent{fl.By.Session, e.Kind, e.Text})
	return nil
}

func (f *fakeSend) list() []sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sent(nil), f.got...)
}

func follow(t *testing.T, dir, who, until string) {
	t.Helper()
	if err := card.AddFollower(dir, card.Follower{By: card.Who{Kind: "codex", Session: who}, Route: "codex", Target: who, Until: until}); err != nil {
		t.Fatal(err)
	}
}

func running(frac float64) job.Record {
	return job.Record{ID: 1, Name: "j", State: job.StateRunning, Progress: &job.Progress{Fraction: frac}}
}

func newTestEngine(t *testing.T, f *fakeSend, cur job.Record) (*engine, string, *bytes.Buffer) {
	dir := t.TempDir()
	var log bytes.Buffer
	return newEngine(dir, func() job.Record { return cur }, f.send, &log), dir, &log
}

func TestEngineFiresOnce(t *testing.T) {
	f := &fakeSend{}
	e, dir, _ := newTestEngine(t, f, running(0.1))
	follow(t, dir, "a", "progress:0.5")
	e.Tick(running(0.6))
	e.Tick(running(0.7))
	e.End(job.Record{ID: 1, Name: "j", State: job.StateSucceeded})
	if got := f.list(); len(got) != 1 || got[0].kind != notify.KindMilestone || !bytes.Contains([]byte(got[0].msg), []byte("reached 60%")) {
		t.Errorf("sent %+v", got)
	}
	// A new engine (restarted reader) does not fire it again.
	f2 := &fakeSend{}
	e2 := newEngine(dir, func() job.Record { return running(0.8) }, f2.send, &bytes.Buffer{})
	e2.End(job.Record{ID: 1, Name: "j", State: job.StateSucceeded})
	if got := f2.list(); len(got) != 0 {
		t.Errorf("delivered twice: %+v", got)
	}
}

func TestEngineLateProgress(t *testing.T) {
	f := &fakeSend{}
	e, dir, _ := newTestEngine(t, f, running(0.7))
	e.Tick(running(0.7))
	follow(t, dir, "late", "progress:0.5")
	e.Tick(running(0.7))
	e.End(job.Record{ID: 1, State: job.StateSucceeded})
	if got := f.list(); len(got) != 1 || got[0].kind != notify.KindMilestone {
		t.Errorf("sent %+v", got)
	}
}

func TestEngineMatchOnlyNewLines(t *testing.T) {
	f := &fakeSend{}
	e, dir, _ := newTestEngine(t, f, running(0.1))
	e.Line("epoch 3 done")
	follow(t, dir, "m", "match:epoch [0-9]+ done")
	e.Line("epoch 3 done") // not yet known to the engine
	e.Tick(running(0.1))
	e.Line("loss 0.3")
	if n := len(f.list()); n != 0 {
		t.Fatalf("fired on an old or unmatched line: %d", n)
	}
	e.Line("epoch 4 done")
	e.End(job.Record{ID: 1, State: job.StateSucceeded})
	if got := f.list(); len(got) != 1 || got[0].kind != notify.KindMilestone {
		t.Errorf("sent %+v", got)
	}
}

func TestEngineEndUnmet(t *testing.T) {
	f := &fakeSend{}
	e, dir, _ := newTestEngine(t, f, running(0.1))
	follow(t, dir, "p", "progress:0.5")
	follow(t, dir, "s", "stalled")
	follow(t, dir, "d", "done")
	e.Tick(running(0.2))
	e.End(job.Record{ID: 1, Name: "j", State: job.StateFailed, Exit: &job.Exit{Code: 1}, Progress: &job.Progress{Fraction: 0.3}})
	got := f.list()
	if len(got) != 3 {
		t.Fatalf("sent %+v", got)
	}
	want := map[string]string{"p": "before reaching 50%", "s": "without a stall", "d": "failed (exit 1)"}
	for _, s := range got {
		if s.kind != notify.KindEnd || !bytes.Contains([]byte(s.msg), []byte(want[s.who])) {
			t.Errorf("%s got %q", s.who, s.msg)
		}
	}
}

func TestEngineStalledAndUnfollow(t *testing.T) {
	f := &fakeSend{}
	e, dir, _ := newTestEngine(t, f, running(0.1))
	follow(t, dir, "s", "stalled")
	follow(t, dir, "gone", "done")
	if err := card.AddFollower(dir, card.Follower{By: card.Who{Kind: "codex", Session: "gone"}, Route: "codex", Target: "gone", Removed: true}); err != nil {
		t.Fatal(err)
	}
	r := running(0.1)
	r.Stalled = true
	e.Tick(r)
	e.End(job.Record{ID: 1, State: job.StateSucceeded})
	if got := f.list(); len(got) != 1 || got[0].who != "s" || got[0].kind != notify.KindStall {
		t.Errorf("sent %+v", got)
	}
}

func TestEngineParallelDelivery(t *testing.T) {
	f := &fakeSend{sleep: 300 * time.Millisecond}
	e, dir, _ := newTestEngine(t, f, running(0.1))
	for _, w := range []string{"0", "1", "2", "3", "4", "5", "6", "7", "8", "9"} {
		follow(t, dir, w, "done")
	}
	start := time.Now()
	e.End(job.Record{ID: 1, State: job.StateSucceeded})
	if d := time.Since(start); d > time.Second || len(f.list()) != 10 {
		t.Errorf("End took %v and sent %d", d, len(f.list()))
	}
}

func TestEngineRefollowAfterDelivery(t *testing.T) {
	f := &fakeSend{}
	e, dir, _ := newTestEngine(t, f, running(0.1))
	follow(t, dir, "m", "match:ERROR")
	e.Tick(running(0.1))
	e.Line("ERROR one")
	time.Sleep(5 * time.Millisecond)
	follow(t, dir, "m", "match:ERROR")
	e.Tick(running(0.1))
	e.Line("ERROR two")
	e.End(job.Record{ID: 1, State: job.StateSucceeded})
	if got := f.list(); len(got) != 2 {
		t.Errorf("sent %+v, want one message per registration", got)
	}
}

func TestEngineWarnsNoAnswer(t *testing.T) {
	dir := t.TempDir()
	var log bytes.Buffer
	hang := func(ctx context.Context, _ card.Follower, _ notify.Event) error {
		<-ctx.Done()
		return errors.New("signal: killed")
	}
	e := newEngine(dir, func() job.Record { return running(0.1) }, hang, &log)
	e.timeout = 50 * time.Millisecond
	follow(t, dir, "h", "done")
	e.End(job.Record{ID: 1, State: job.StateSucceeded})
	if !strings.Contains(log.String(), "no answer within 50ms") {
		t.Errorf("log %q", log.String())
	}
}

func TestEngineMilestoneSaysWhat(t *testing.T) {
	var got notify.Event
	var mu sync.Mutex
	send := func(_ context.Context, _ card.Follower, e notify.Event) error {
		mu.Lock()
		got = e
		mu.Unlock()
		return nil
	}
	dir := t.TempDir()
	e := newEngine(dir, func() job.Record { return running(0.6) }, send, &bytes.Buffer{})
	follow(t, dir, "p", "progress:0.5")
	e.Tick(running(0.6))
	e.End(job.Record{ID: 1, State: job.StateSucceeded})
	if got.What != "reached 60%" {
		t.Errorf("What = %q", got.What)
	}
}
