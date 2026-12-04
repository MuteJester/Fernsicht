package card

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
	"github.com/MuteJester/fernsicht/cli/internal/notify"
)

// Message is the one line a follower gets: what happened (or, at the
// end, that its condition was never met), the card's when-done line and
// where to read more. It never holds output or the command line, and
// text from the card passes through notify.Inert, so the line is safe
// as an argument to codex (a cmd.exe script on some Windows installs).
func Message(rec job.Record, c Card, until string, met bool) string {
	head := fmt.Sprintf("fernsicht: job %d (%s)", rec.ID, notify.Inert(rec.DisplayName()))
	took := job.FormatDuration(time.Duration(rec.ElapsedSec * float64(time.Second)))
	var what string
	switch {
	case rec.State.Terminal() || rec.State == job.StateLost:
		what = endWord(rec) + " after " + took
		if !met {
			what += unmet(until)
		}
	case until == "stalled":
		quiet := "no output"
		d := time.Duration(rec.QuietForSec * float64(time.Second))
		if rec.ProgressStalled && rec.Progress != nil && !rec.Progress.UpdatedAt.IsZero() {
			quiet = "no progress"
			at := rec.HeartbeatAt
			if at.IsZero() {
				at = time.Now()
			}
			d = at.Sub(rec.Progress.UpdatedAt)
		}
		what = fmt.Sprintf("looks stalled: %s for %s", quiet, job.FormatDuration(d))
	case strings.HasPrefix(until, "progress:"):
		pct := 0
		if rec.Progress != nil {
			pct = job.DisplayPercent(rec.Progress.Fraction, rec.State)
		}
		what = fmt.Sprintf("reached %d%% after %s", pct, took)
	case strings.HasPrefix(until, "match:"):
		what = fmt.Sprintf("printed a line matching %s after %s", notify.Inert(strings.TrimPrefix(until, "match:")), took)
	default:
		what = string(rec.State) + " after " + took
	}
	parts := []string{head + " " + what}
	if c.WhenDone != "" {
		parts = append(parts, "when done: "+notify.Inert(c.WhenDone))
	}
	parts = append(parts, fmt.Sprintf("card: fernsicht card %d", rec.ID))
	if rec.State == job.StateFailed {
		parts = append(parts, fmt.Sprintf("errors: fernsicht logs %d --errors", rec.ID))
	}
	return strings.Join(parts, " · ")
}

func endWord(rec job.Record) string {
	w := string(rec.State)
	if rec.State == job.StateFailed && rec.Exit != nil {
		if rec.Exit.Signal != nil {
			w += fmt.Sprintf(" (signal %d)", *rec.Exit.Signal)
		} else {
			w += fmt.Sprintf(" (exit %d)", rec.Exit.Code)
		}
	}
	return w
}

// unmet says which condition the job ended without meeting.
func unmet(until string) string {
	switch {
	case until == "stalled":
		return " without a stall"
	case strings.HasPrefix(until, "progress:"):
		f, _ := strconv.ParseFloat(strings.TrimPrefix(until, "progress:"), 64)
		return fmt.Sprintf(" before reaching %s%%", strconv.FormatFloat(f*100, 'f', -1, 64))
	case strings.HasPrefix(until, "match:"):
		return " without a line matching " + notify.Inert(strings.TrimPrefix(until, "match:"))
	}
	return ""
}
