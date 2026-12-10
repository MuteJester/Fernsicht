package notify

import (
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

func busySilentRec() job.Record {
	return job.Record{ID: 4, Name: "sim", State: job.StateRunning, Busy: true, BusySilent: true, QuietForSec: 3700, ElapsedSec: 4000}
}

// One busy-silent alert per job, through the configured channels when
// [notify] on has "stalled", and one wake; never after the end.
func TestPlanBusySilentOnce(t *testing.T) {
	conf, expl, w := &recChan{name: "c"}, &recChan{name: "e"}, &recChan{name: "codex"}
	p := newPlan(conf, expl)
	p.Wake = w
	for range 3 {
		p.BusySilent(busySilentRec())
	}
	if conf.n() != 1 || expl.n() != 0 || w.n() != 1 {
		t.Fatalf("configured %d explicit %d wake %d, want 1 0 1", conf.n(), expl.n(), w.n())
	}
	if conf.got[0].Kind != KindBusySilent {
		t.Errorf("kind %s", conf.got[0].Kind)
	}
	// The wake for a later stall is still sent.
	p.Stall(busySilentRec())
	if got := kinds(w); len(got) != 2 || got[1] != KindStall {
		t.Errorf("wake got %v", got)
	}
	p.End(endRec(job.StateSucceeded, 2*time.Hour))
	p2 := newPlan(conf, expl)
	p2.End(endRec(job.StateSucceeded, 2*time.Hour))
	before := conf.n()
	p2.BusySilent(busySilentRec())
	off := newPlan(conf, expl)
	delete(off.On, "stalled")
	off.BusySilent(busySilentRec())
	quiet := newPlan(conf, expl)
	quiet.Silence = true
	quiet.BusySilent(busySilentRec())
	if conf.n() != before {
		t.Errorf("alerts after end, with stalled off or silenced: %d", conf.n()-before)
	}
}

func TestMessageBusySilent(t *testing.T) {
	title, body := Message(Event{Kind: KindBusySilent, Job: busySilentRec()})
	if title != "fernsicht: sim BUSY, SILENT" {
		t.Errorf("title %q", title)
	}
	if body != `job 4 "sim" has printed nothing for 1h1m but keeps a CPU busy: maybe a hang` {
		t.Errorf("body %q", body)
	}
	wake := WakeText(Event{Kind: KindBusySilent, Job: busySilentRec()})
	for _, want := range []string{"job 4 (sim)", "nothing for 1h1m", "fernsicht logs 4", "fernsicht stop 4"} {
		if !strings.Contains(wake, want) {
			t.Errorf("wake %q lacks %q", wake, want)
		}
	}
	if p, tag := ntfyStyle(Event{Kind: KindBusySilent, Job: busySilentRec()}); p != "default" || tag != "hourglass" {
		t.Errorf("ntfy style %s %s", p, tag)
	}
}
