package notify

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// WakeTimeout bounds one message to the agent session: a hung `codex`
// delays the detached supervisor's exit by at most about this long.
const WakeTimeout = 20 * time.Second

// CodexWake messages the Codex session thread through the codex binary
// at exe (`codex queue --thread ID --message TEXT`). It never resumes
// the session: an open one reads the message now, a closed one when it
// is resumed.
func CodexWake(exe, thread string) Channel { return codexWake{exe, thread} }

type codexWake struct{ exe, thread string }

func (codexWake) Name() string { return "codex" }

func (c codexWake) Send(ctx context.Context, e Event) error {
	msg := WakeText(e)
	if e.Text != "" {
		msg = e.Text // built with Inert by its writer
	}
	cmd := desktopCommand(ctx, []string{c.exe, "queue", "--thread", c.thread, "--message", msg})
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	// A child of codex that keeps the pipe open must not hold Wait.
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("no answer within %s", WakeTimeout)
		}
		if msg := firstLine(out.String()); msg != "" {
			return fmt.Errorf("%v: %s", err, msg)
		}
		return err
	}
	return nil
}

// inert keeps a job name to characters no shell acts on: with an npm
// install on Windows, codex is a .cmd that cmd.exe runs, and cmd.exe
// reads &, |, <, >, ^, % and ! inside arguments.
func inert(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case strings.ContainsRune(" ._-/:+=,@#[]{}()~", r):
			return r
		case r > 127 && unicode.IsPrint(r):
			return r
		}
		return '_'
	}, s)
	return strings.TrimSpace(s)
}

// Inert is inert for text that goes into a wake message: a job name,
// a card's when-done line, a pattern.
func Inert(s string) string { return inert(s) }

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return clean(s)
}

// WakeText is the one-line message an agent session gets: what
// happened and the command to look closer. It never holds the job's
// output or command line.
func WakeText(e Event) string {
	r := e.Job
	head := fmt.Sprintf("fernsicht: job %d (%s)", r.ID, inert(r.DisplayName()))
	if e.Kind == KindBusySilent {
		return fmt.Sprintf("%s has printed nothing for %s but keeps a CPU busy: maybe a hang. Look: fernsicht logs %d; stop it with: fernsicht stop %d",
			head, job.FormatDuration(secs(r.QuietForSec)), r.ID, r.ID)
	}
	if e.Kind == KindStall {
		what := "no output"
		if r.ProgressStalled {
			what = "no progress"
		}
		return fmt.Sprintf("%s looks stalled: %s for %s. Check: fernsicht status %d; stop it with: fernsicht stop %d",
			head, what, job.FormatDuration(stalledFor(e)), r.ID, r.ID)
	}
	what := string(r.State)
	if r.State == job.StateFailed && r.Exit != nil {
		if r.Exit.Signal != nil {
			what += fmt.Sprintf(" (signal %d)", *r.Exit.Signal)
		} else {
			what += fmt.Sprintf(" (exit %d)", r.Exit.Code)
		}
	}
	took := job.FormatDuration(time.Duration(r.ElapsedSec * float64(time.Second)))
	s := fmt.Sprintf("%s %s after %s. Details: fernsicht status %d", head, what, took, r.ID)
	if r.State == job.StateFailed {
		s += fmt.Sprintf("; error lines: fernsicht logs %d --errors", r.ID)
	}
	return s
}
