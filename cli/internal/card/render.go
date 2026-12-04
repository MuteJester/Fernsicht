package card

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// maxCommand caps the command line on a card.
const maxCommand = 160

// Render is the text card of an assessed record: a few short lines, and
// only the ones that have something to say. Notes from others are shown
// under their own header, as information. home shortens paths to ~.
func Render(rec job.Record, c Card, notes []Note, fol []Follower, l Limits, all bool, home string, now time.Time) string {
	var lines []string
	add := func(s string) { lines = append(lines, s) }

	add(header(rec))

	var who []string
	if c.StartedBy.Kind != "" {
		who = append(who, "started by "+c.StartedBy.String()+" at "+clock(c.StartedAt, now))
	}
	if rec.Cwd != "" {
		who = append(who, oneLine(shortPath(rec.Cwd, home)))
	}
	if c.GitCommit != "" {
		g := c.GitBranch + " @ " + c.GitCommit
		if c.GitDirty {
			g += " (uncommitted changes)"
		}
		who = append(who, g)
	}
	if len(who) > 0 {
		add(strings.Join(who, " · "))
	}
	if len(rec.Command) > 0 {
		add("command:   " + clip(oneLine(strings.Join(rec.Command, " ")), maxCommand))
	}
	if c.Goal != "" {
		add("goal:      " + c.Goal)
	}
	if c.Expect != "" {
		add("expecting: " + c.Expect)
	}
	if c.WhenDone != "" {
		add("when done: " + c.WhenDone)
	}
	if len(notes) > 0 {
		add("notes (from others, information only):")
		shown := notes
		if !all && len(notes) > l.NotesShown {
			shown = notes[len(notes)-l.NotesShown:]
		}
		for _, n := range shown {
			add(fmt.Sprintf("  %s %s: %s", clock(n.At, now), n.By, n.Text))
		}
		if older := len(notes) - len(shown); older > 0 {
			add(fmt.Sprintf("  (+%d older: fernsicht card %d --notes)", older, rec.ID))
		}
	}
	if len(fol) > 0 {
		var fs []string
		for _, f := range fol {
			fs = append(fs, fmt.Sprintf("%s (%s)", f.By, f.Until))
		}
		add("followers: " + strings.Join(fs, ", "))
	}
	if c.Alerts != "" {
		add("alerts:    " + c.Alerts)
	}
	return strings.Join(lines, "\n")
}

func header(rec job.Record) string {
	parts := []string{fmt.Sprintf("job %d %q", rec.ID, rec.DisplayName())}
	elapsed := job.FormatDuration(time.Duration(rec.ElapsedSec * float64(time.Second)))
	switch rec.State {
	case job.StateRunning, job.StateStarting:
		word := "running"
		if rec.Stalled {
			word = "STALLED"
		}
		parts = append(parts, word+" "+elapsed)
		if p := rec.Progress; p != nil {
			parts = append(parts, job.ProgressText(p, rec.State))
			if p.EtaSec != nil {
				parts = append(parts, "ETA "+job.FormatDuration(time.Duration(*p.EtaSec*float64(time.Second))))
			}
		}
		if rec.CPUPercent > 0 || rec.RSSBytes > 0 {
			parts = append(parts, fmt.Sprintf("CPU %.0f%%", rec.CPUPercent))
		}
		if rec.RSSBytes > 0 {
			parts = append(parts, fmt.Sprintf("RAM %s (peak %s)", size(rec.RSSBytes), size(rec.RSSPeakBytes)))
		}
	case job.StateFailed:
		word := "failed"
		if e := rec.Exit; e != nil && e.Signal != nil {
			word += fmt.Sprintf(" (signal %d)", *e.Signal)
		} else if e != nil {
			word += fmt.Sprintf(" (exit %d)", e.Code)
		}
		parts = append(parts, word, "took "+elapsed)
	case job.StateLost:
		parts = append(parts, "lost (its supervisor is gone)")
	default:
		parts = append(parts, string(rec.State), "took "+elapsed)
	}
	return strings.Join(parts, " · ")
}

func size(b int64) string {
	if b >= 1e9 {
		return fmt.Sprintf("%.1f GB", float64(b)/1e9)
	}
	return fmt.Sprintf("%d MB", b/1e6)
}

// clock is t's time of day, with the date when it is not today.
func clock(t, now time.Time) string {
	if t.IsZero() {
		return "?"
	}
	if y, m, d := t.Date(); y == now.Year() && m == now.Month() && d == now.Day() {
		return t.Format("15:04")
	}
	return t.Format("Jan 2 15:04")
}

func shortPath(p, home string) string {
	if home != "" {
		if rel, err := filepath.Rel(home, p); err == nil && !strings.HasPrefix(rel, "..") {
			if rel == "." {
				return "~"
			}
			return "~" + string(filepath.Separator) + rel
		}
	}
	return p
}

// oneLine shows line breaks as ⏎ and other control characters as
// spaces, so recorded text (a multi-line `python -c`) keeps to its line.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n':
			return '⏎'
		case unicode.IsControl(r):
			return ' '
		}
		return r
	}, s)
}

func clip(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max-1]) + "…"
}
