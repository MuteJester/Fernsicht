package notify

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/cfg"
	"github.com/MuteJester/fernsicht/cli/internal/job"
)

type recChan struct {
	name string
	err  error
	mu   sync.Mutex
	got  []Event
}

func (c *recChan) Name() string { return c.name }
func (c *recChan) Send(_ context.Context, e Event) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, e)
	return c.err
}
func (c *recChan) n() int { c.mu.Lock(); defer c.mu.Unlock(); return len(c.got) }

func endRec(st job.State, elapsed time.Duration) job.Record {
	return job.Record{ID: 1, Name: "j", State: st, ElapsedSec: elapsed.Seconds(), Exit: &job.Exit{}}
}

func newPlan(conf, expl *recChan) *Plan {
	return &Plan{
		Configured:  []Channel{conf},
		Explicit:    []Channel{expl},
		On:          map[string]bool{"failed": true, "stalled": true, "succeeded": true},
		MinDuration: time.Minute,
		ErrLog:      &bytes.Buffer{},
	}
}

func TestPlanEndRules(t *testing.T) {
	cases := []struct {
		name          string
		st            job.State
		elapsed       time.Duration
		force, silent bool
		on            []string
		conf, expl    int
	}{
		{"long failure", job.StateFailed, 2 * time.Minute, false, false, nil, 1, 1},
		{"short failure skipped", job.StateFailed, 10 * time.Second, false, false, nil, 0, 1},
		{"short failure forced", job.StateFailed, 10 * time.Second, true, false, nil, 1, 1},
		{"silenced", job.StateFailed, 2 * time.Minute, true, true, nil, 0, 1},
		{"canceled not in on", job.StateCanceled, 2 * time.Minute, false, false, nil, 0, 1},
		{"succeeded off", job.StateSucceeded, 2 * time.Minute, false, false, []string{"failed"}, 0, 1},
	}
	for _, c := range cases {
		conf, expl := &recChan{name: "c"}, &recChan{name: "e"}
		p := newPlan(conf, expl)
		p.Force, p.Silence = c.force, c.silent
		if c.on != nil {
			p.On = map[string]bool{}
			for _, o := range c.on {
				p.On[o] = true
			}
		}
		p.End(endRec(c.st, c.elapsed))
		if conf.n() != c.conf || expl.n() != c.expl {
			t.Errorf("%s: configured %d explicit %d, want %d %d", c.name, conf.n(), expl.n(), c.conf, c.expl)
		}
	}
}

func TestStallAlertsCapped(t *testing.T) {
	conf, expl := &recChan{name: "c"}, &recChan{name: "e"}
	p := newPlan(conf, expl)
	rec := endRec(job.StateRunning, time.Minute)
	for range 5 {
		p.Stall(rec)
	}
	if conf.n() != 3 || expl.n() != 0 {
		t.Fatalf("stall alerts: configured %d explicit %d, want 3 0", conf.n(), expl.n())
	}
	p.End(endRec(job.StateFailed, 2*time.Minute))
	p.Stall(rec)
	if conf.n() != 4 { // 3 stalls + the end
		t.Fatalf("configured got %d alerts, want 4 (no stall after end)", conf.n())
	}
	for _, e := range conf.got[:3] {
		if e.Kind != KindStall {
			t.Errorf("kind = %s", e.Kind)
		}
	}
}

func TestStallOffOrSilenced(t *testing.T) {
	conf, expl := &recChan{name: "c"}, &recChan{name: "e"}
	p := newPlan(conf, expl)
	delete(p.On, "stalled")
	p.Stall(endRec(job.StateRunning, time.Minute))
	p2 := newPlan(conf, expl)
	p2.Silence = true
	p2.Stall(endRec(job.StateRunning, time.Minute))
	if conf.n() != 0 {
		t.Fatalf("got %d stall alerts, want 0", conf.n())
	}
}

func TestPlanWarnsOnFailure(t *testing.T) {
	conf := &recChan{name: "ntfy", err: errors.New("down")}
	p := newPlan(conf, &recChan{name: "e"})
	var log bytes.Buffer
	p.ErrLog = &log
	p.End(endRec(job.StateFailed, 2*time.Minute))
	if !strings.Contains(log.String(), "[fernsicht] warn: notify ntfy: down") {
		t.Fatalf("log = %q", log.String())
	}
}

func TestNilPlanIsSafe(t *testing.T) {
	var p *Plan
	p.Stall(endRec(job.StateRunning, time.Minute))
	p.End(endRec(job.StateFailed, time.Minute))
}

func TestPlanFromConfig(t *testing.T) {
	chans, on, min, err := PlanFromConfig(nil)
	if err != nil || len(chans) != 0 || !on["failed"] || !on["stalled"] || !on["succeeded"] || on["canceled"] || min != time.Minute {
		t.Fatalf("defaults: %v %v %v %v", chans, on, min, err)
	}
	chans, on, min, err = PlanFromConfig(&cfg.NotifySection{
		NtfyURL: "https://ntfy.sh/x", Desktop: true, Webhook: "http://h", Command: "true",
		On: []string{"canceled"}, MinDuration: "30s",
	})
	if err != nil || len(chans) != 4 || !on["canceled"] || on["failed"] || min != 30*time.Second {
		t.Fatalf("full: %d %v %v %v", len(chans), on, min, err)
	}
	names := []string{}
	for _, c := range chans {
		names = append(names, c.Name())
	}
	if strings.Join(names, ",") != "ntfy,desktop,webhook,command" {
		t.Errorf("order = %v", names)
	}
	if _, _, _, err := PlanFromConfig(&cfg.NotifySection{MinDuration: "soon"}); err == nil || !strings.Contains(err.Error(), "min_duration") {
		t.Errorf("bad min_duration err = %v", err)
	}
	if _, _, _, err := PlanFromConfig(&cfg.NotifySection{On: []string{"exploded"}}); err == nil || !strings.Contains(err.Error(), "exploded") {
		t.Errorf("bad on err = %v", err)
	}
}
