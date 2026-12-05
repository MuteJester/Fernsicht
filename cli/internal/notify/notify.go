// Package notify tells a person about a job: it formats one short
// alert from a job record and sends it through every configured
// channel (ntfy, desktop, webhook, command) at once.
//
// Alerts never carry the command's output. The ntfy, desktop and
// command channels carry only the job's id, name, state, exit code,
// duration, progress and host, not its command line (argv can hold
// secrets); the webhook posts the job record, which includes it.
package notify

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// Kind is what happened to the job.
type Kind string

const (
	KindEnd   Kind = "end"   // the job finished: succeeded, failed or canceled
	KindStall Kind = "stall" // the job is running but has stopped advancing
	// KindMilestone: a follower's condition (progress fraction or an
	// output line) was met while the job runs.
	KindMilestone Kind = "milestone"
	// KindBusySilent: the job has printed nothing for a long time but
	// keeps a CPU busy; maybe a spinning hang. Sent once per job.
	KindBusySilent Kind = "busy_silent"
)

// Event is one alert to send.
type Event struct {
	Kind Kind
	Job  job.Record
	At   time.Time // when it happened; zero means now
	// Text is a follower's one-line message. The Codex, command and
	// desktop channels send it instead of their own text; ntfy and
	// webhooks ignore it (it can hold card text, which stays on this
	// machine).
	Text string
	// What says what a milestone was ("reached 52%", "printed a
	// matching line"); never card text.
	What string
}

// Channel sends alerts one way.
type Channel interface {
	Name() string
	Send(ctx context.Context, e Event) error
}

// Message renders the alert's title and one-line body.
func Message(e Event) (title, body string) {
	r := e.Job
	name := clean(r.DisplayName())
	if e.Kind == KindMilestone && e.What != "" {
		what := clean(e.What)
		title = fmt.Sprintf("fernsicht: %s %s", name, what)
		head := fmt.Sprintf("job %d %q %s after %s", r.ID, name, what, job.FormatDuration(secs(r.ElapsedSec)))
		return title, strings.Join(append([]string{head}, tail(r)...), " · ")
	}
	if e.Kind == KindBusySilent {
		title = fmt.Sprintf("fernsicht: %s BUSY, SILENT", name)
		head := fmt.Sprintf("job %d %q has printed nothing for %s but keeps a CPU busy: maybe a hang", r.ID, name, job.FormatDuration(secs(r.QuietForSec)))
		return title, strings.Join(append([]string{head}, tail(r)...), " · ")
	}
	if e.Kind == KindStall {
		title = fmt.Sprintf("fernsicht: %s STALLED", name)
		what := "no progress"
		if r.Progress == nil {
			what = "no output" // a job without a bar stalls by going quiet
		}
		parts := []string{fmt.Sprintf("job %d %q %s for %s", r.ID, name, what, job.FormatDuration(stalledFor(e)))}
		return title, strings.Join(append(parts, tail(r)...), " · ")
	}

	word := string(r.State)
	if r.State == job.StateFailed {
		word = "FAILED"
	}
	title = fmt.Sprintf("fernsicht: %s %s", name, word)
	head := fmt.Sprintf("job %d %q %s", r.ID, name, r.State)
	if r.State == job.StateFailed && r.Exit != nil {
		if r.Exit.Signal != nil {
			head += fmt.Sprintf(" (signal %d)", *r.Exit.Signal)
		} else {
			head += fmt.Sprintf(" (exit %d)", r.Exit.Code)
		}
	}
	head += " after " + job.FormatDuration(secs(r.ElapsedSec))
	return title, strings.Join(append([]string{head}, tail(r)...), " · ")
}

// tail is the progress and host parts that follow the head, if known.
func tail(r job.Record) []string {
	var parts []string
	if r.Progress != nil {
		parts = append(parts, job.ProgressText(r.Progress, r.State))
	}
	if h := clean(r.Host); h != "" {
		parts = append(parts, h)
	}
	return parts
}

// stalledFor is how long the job has gone without advancing.
func stalledFor(e Event) time.Duration {
	r := e.Job
	if r.ProgressStalled && r.Progress != nil && !r.Progress.UpdatedAt.IsZero() {
		at := e.At
		if at.IsZero() {
			at = time.Now()
		}
		return at.Sub(r.Progress.UpdatedAt)
	}
	return secs(r.QuietForSec)
}

func secs(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// clean replaces control characters (newlines, escapes) with spaces, so
// a job name can't break a header, a notification or a line.
func clean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

// Dispatch sends e through every channel at once and returns one error
// per channel (nil on success), in channel order. It returns by the
// timeout even if a channel ignores its context.
func Dispatch(ctx context.Context, chans []Channel, e Event, timeout time.Duration) []error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	errs := make([]error, len(chans))
	type result struct {
		i   int
		err error
	}
	results := make(chan result, len(chans))
	for i, c := range chans {
		go func() { results <- result{i, c.Send(ctx, e)} }()
	}
	got := make([]bool, len(chans))
	for range chans {
		select {
		case r := <-results:
			errs[r.i], got[r.i] = r.err, true
		case <-ctx.Done():
			for i, c := range chans {
				if !got[i] {
					errs[i] = fmt.Errorf("%s: no answer within %s", c.Name(), job.FormatTimeout(timeout))
				}
			}
			return errs
		}
	}
	return errs
}
