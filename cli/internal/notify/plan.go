package notify

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/cfg"
	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// ChannelTimeout bounds each alert: all channels send at once, so an
// end alert delays the CLI's exit by at most about this long.
const ChannelTimeout = 5 * time.Second

// maxStallAlerts caps stall alerts per job (ntfy's free tier allows
// 250 messages a day).
const maxStallAlerts = 3

// DefaultMinDuration skips end alerts for jobs shorter than this.
const DefaultMinDuration = time.Minute

// events are the values allowed in [notify] on.
var events = []string{"failed", "stalled", "succeeded", "canceled"}

// Plan decides which alerts one job sends, and sends them.
type Plan struct {
	// Configured channels come from [notify] and follow its rules.
	Configured []Channel
	// Explicit channels (--on-end) always fire on end.
	Explicit    []Channel
	On          map[string]bool
	MinDuration time.Duration
	Force       bool // --notify: alert on end whatever the duration
	Silence     bool // --no-notify: no configured alerts for this run
	// Wake messages the agent session that started the job, on its
	// end and its first stall, whatever [notify] says; nil for none.
	Wake   Channel
	ErrLog io.Writer

	mu         sync.Mutex
	stalls     int
	woke       bool
	ended      bool
	busySilent bool
}

// BusySilent alerts once that rec has printed nothing for long while
// keeping a CPU busy, through the configured channels when [notify] on
// has "stalled", and wakes the agent session once. Never after End.
func (p *Plan) BusySilent(rec job.Record) {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.ended || p.busySilent {
		p.mu.Unlock()
		return
	}
	p.busySilent = true
	p.mu.Unlock()
	e := Event{Kind: KindBusySilent, Job: rec, At: time.Now()}
	var wg sync.WaitGroup
	if p.Wake != nil {
		wg.Add(1)
		go func() { defer wg.Done(); p.wake(e) }()
	}
	if !p.Silence && p.On["stalled"] {
		p.send(p.Configured, e)
	}
	wg.Wait()
}

// Stall alerts that rec stopped advancing, through the configured
// channels, at most maxStallAlerts times and never after End.
// It also wakes the agent session on the first stall.
func (p *Plan) Stall(rec job.Record) {
	if p == nil {
		return
	}
	e := Event{Kind: KindStall, Job: rec, At: time.Now()}
	alert := !p.Silence && p.On["stalled"] && len(p.Configured) > 0
	p.mu.Lock()
	if p.ended {
		p.mu.Unlock()
		return
	}
	wake := p.Wake != nil && !p.woke
	p.woke = p.woke || wake
	alert = alert && p.stalls < maxStallAlerts
	if alert {
		p.stalls++
	}
	p.mu.Unlock()
	var wg sync.WaitGroup
	if wake {
		wg.Add(1)
		go func() { defer wg.Done(); p.wake(e) }()
	}
	if alert {
		p.send(p.Configured, e)
	}
	wg.Wait()
}

// End alerts that rec finished and wakes the agent session. It returns
// when every channel and the wake answered or their timeouts
// (ChannelTimeout, WakeTimeout) passed.
func (p *Plan) End(rec job.Record) {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.ended = true
	p.mu.Unlock()
	chans := append([]Channel(nil), p.Explicit...)
	long := p.Force || time.Duration(rec.ElapsedSec*float64(time.Second)) >= p.MinDuration
	if !p.Silence && p.On[string(rec.State)] && long {
		chans = append(chans, p.Configured...)
	}
	e := Event{Kind: KindEnd, Job: rec, At: time.Now()}
	var wg sync.WaitGroup
	if p.Wake != nil {
		wg.Add(1)
		go func() { defer wg.Done(); p.wake(e) }()
	}
	p.send(chans, e)
	wg.Wait()
}

// wake sends e to the agent session, within WakeTimeout.
func (p *Plan) wake(e Event) {
	ctx, cancel := context.WithTimeout(context.Background(), WakeTimeout)
	defer cancel()
	if err := p.Wake.Send(ctx, e); err != nil {
		fmt.Fprintf(p.errLog(), "[fernsicht] warn: notify %s: %s\n", p.Wake.Name(), err)
	}
}

func (p *Plan) errLog() io.Writer {
	if p.ErrLog == nil {
		return os.Stderr
	}
	return p.ErrLog
}

func (p *Plan) send(chans []Channel, e Event) {
	if len(chans) == 0 {
		return
	}
	log := p.errLog()
	for i, err := range Dispatch(context.Background(), chans, e, ChannelTimeout) {
		if err != nil {
			msg := strings.TrimPrefix(err.Error(), chans[i].Name()+": ")
			fmt.Fprintf(log, "[fernsicht] warn: notify %s: %s\n", chans[i].Name(), msg)
		}
	}
}

// PlanFromConfig reads [notify]: its channels in a fixed order (ntfy,
// desktop, webhook, command), the events to alert on and the minimum
// duration for end alerts. A nil section gives no channels and the
// defaults.
func PlanFromConfig(c *cfg.NotifySection) (chans []Channel, on map[string]bool, min time.Duration, err error) {
	on = map[string]bool{"failed": true, "stalled": true, "succeeded": true}
	min = DefaultMinDuration
	if c == nil {
		return nil, on, min, nil
	}
	if c.On != nil {
		on = map[string]bool{}
		for _, o := range c.On {
			if !isEvent(o) {
				return nil, nil, 0, fmt.Errorf("[notify] on: unknown event %q (want %s)", o, strings.Join(events, ", "))
			}
			on[o] = true
		}
	}
	if c.MinDuration != "" {
		d, perr := time.ParseDuration(c.MinDuration)
		if perr != nil || d < 0 {
			return nil, nil, 0, fmt.Errorf("[notify] min_duration: invalid %q (want a duration like 1m)", c.MinDuration)
		}
		min = d
	}
	if c.NtfyURL != "" {
		chans = append(chans, Ntfy(c.NtfyURL))
	}
	if c.Desktop {
		chans = append(chans, Desktop())
	}
	if c.Webhook != "" {
		chans = append(chans, Webhook(c.Webhook))
	}
	if c.Command != "" {
		chans = append(chans, Command(c.Command))
	}
	return chans, on, min, nil
}

func isEvent(s string) bool {
	for _, e := range events {
		if e == s {
			return true
		}
	}
	return false
}
