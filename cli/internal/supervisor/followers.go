package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/card"
	"github.com/MuteJester/fernsicht/cli/internal/job"
	"github.com/MuteJester/fernsicht/cli/internal/notify"
)

// sendFunc delivers one follower's message.
type sendFunc func(ctx context.Context, f card.Follower, e notify.Event) error

// engine sends each follower of a job its one message: when its
// condition holds, or at the end. It learns about new followers on
// Tick (every second) and never blocks the job's output: messages are
// sent in the background, and End waits for all of them.
type engine struct {
	dir    string
	rec    func() job.Record
	send   sendFunc
	errLog io.Writer
	// timeout bounds each send (notify.WakeTimeout).
	timeout time.Duration

	mu        sync.Mutex
	size      int64 // followers.jsonl size at the last read
	fol       []card.Follower
	match     map[string]*regexp.Regexp // by follower key
	delivered map[string]bool
	ended     bool
	wg        sync.WaitGroup
}

func newEngine(dir string, rec func() job.Record, send sendFunc, errLog io.Writer) *engine {
	e := &engine{dir: dir, rec: rec, send: send, errLog: errLog, timeout: notify.WakeTimeout, size: -1, match: map[string]*regexp.Regexp{}}
	d, err := card.Delivered(dir)
	if err != nil {
		e.warn("followers: %v", err)
	}
	if d == nil {
		d = map[string]bool{}
	}
	e.delivered = d
	e.mu.Lock()
	e.refreshLocked()
	e.mu.Unlock()
	return e
}

func (e *engine) warn(format string, a ...any) {
	fmt.Fprintf(e.errLog, "[fernsicht] warn: "+format+"\n", a...)
}

// refreshLocked re-reads followers.jsonl when its size changed.
func (e *engine) refreshLocked() {
	fi, err := os.Stat(filepath.Join(e.dir, "followers.jsonl"))
	if err != nil || fi.Size() == e.size {
		return
	}
	fol, err := card.Followers(e.dir)
	if err != nil {
		e.warn("followers: %v", err)
		return
	}
	e.size, e.fol = fi.Size(), fol
	for _, f := range fol {
		if pat, ok := strings.CutPrefix(f.Until, "match:"); ok && e.match[f.Key()] == nil {
			if re, err := regexp.Compile(pat); err == nil {
				e.match[f.Key()] = re
			}
		}
	}
}

// Line fires match followers on a line of output.
func (e *engine) Line(text string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ended || len(e.match) == 0 {
		return
	}
	var r *job.Record
	for _, f := range e.fol {
		re := e.match[f.Key()]
		if re == nil || e.delivered[f.Key()] || !re.MatchString(text) {
			continue
		}
		if r == nil {
			cur := e.rec()
			r = &cur
		}
		e.fireLocked(f, *r, notify.KindMilestone, true)
	}
}

// Tick picks up new followers and fires those whose condition holds
// for r: stalled now, or progress at or past their fraction.
func (e *engine) Tick(r job.Record) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.ended {
		return
	}
	e.refreshLocked()
	for _, f := range e.fol {
		if e.delivered[f.Key()] {
			continue
		}
		switch {
		case f.Until == "stalled" && r.Stalled:
			e.fireLocked(f, r, notify.KindStall, true)
		case strings.HasPrefix(f.Until, "progress:") && reached(r, f.Until):
			e.fireLocked(f, r, notify.KindMilestone, true)
		}
	}
}

// End sends every follower that has not had its message the end
// message, all at once, and waits for every send (each bounded by
// notify.WakeTimeout).
func (e *engine) End(r job.Record) {
	e.mu.Lock()
	e.ended = true
	e.refreshLocked()
	for _, f := range e.fol {
		if e.delivered[f.Key()] {
			continue
		}
		met := f.Until == "done" || (strings.HasPrefix(f.Until, "progress:") && reached(r, f.Until))
		e.fireLocked(f, r, notify.KindEnd, met)
	}
	e.mu.Unlock()
	e.wg.Wait()
}

// milestone says, without card text, what a milestone was.
func milestone(r job.Record, until string, kind notify.Kind) string {
	if kind != notify.KindMilestone {
		return ""
	}
	if strings.HasPrefix(until, "progress:") && r.Progress != nil {
		return fmt.Sprintf("reached %d%%", job.DisplayPercent(r.Progress.Fraction, r.State))
	}
	return "printed a matching line"
}

func reached(r job.Record, until string) bool {
	f, err := strconv.ParseFloat(strings.TrimPrefix(until, "progress:"), 64)
	return err == nil && r.Progress != nil && r.Progress.Fraction >= f
}

// fireLocked marks f delivered and sends its message in the background.
func (e *engine) fireLocked(f card.Follower, r job.Record, kind notify.Kind, met bool) {
	key := f.Key()
	e.delivered[key] = true
	if err := card.MarkDelivered(e.dir, key, time.Now()); err != nil {
		e.warn("followers: %v", err)
	}
	c, _ := card.Read(e.dir)
	ev := notify.Event{Kind: kind, Job: r, At: time.Now(), Text: card.Message(r, c, f.Until, met), What: milestone(r, f.Until, kind)}
	timeout := e.timeout
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if err := e.send(ctx, f, ev); err != nil {
			if ctx.Err() != nil {
				err = fmt.Errorf("no answer within %s", timeout)
			}
			e.warn("follower %s (%s): %v", f.By, f.Route, err)
		}
	}()
}

// followerSend delivers by route: a Codex session, the alert channels
// the job's supervisor loaded at start, or a shell command.
func followerSend(configured []notify.Channel) sendFunc {
	return func(ctx context.Context, f card.Follower, e notify.Event) error {
		switch f.Route {
		case "codex":
			exe, err := exec.LookPath("codex")
			if err != nil {
				return errors.New("codex not found on PATH")
			}
			return notify.CodexWake(exe, f.Target).Send(ctx, e)
		case "notify":
			if len(configured) == 0 {
				return errors.New("no alert channels configured ([notify])")
			}
			return errors.Join(notify.Dispatch(ctx, configured, e, notify.ChannelTimeout)...)
		case "command":
			return notify.Command(f.Target).Send(ctx, e)
		}
		return fmt.Errorf("unknown route %q", f.Route)
	}
}
