package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
	"golang.org/x/term"
)

const (
	defaultWatchEvery = 10
	watchLineMax      = 300
)

// defaultWatchEveryFor is the milestone step: every line wakes an agent
// that reads watch through a monitor, so off a terminal it is coarser.
func defaultWatchEveryFor(terminal bool) int {
	if terminal {
		return defaultWatchEvery
	}
	return 25
}

// lostCheckEvery is how often watchJob re-assesses the job for "lost".
var lostCheckEvery = 5 * time.Second

// watchCommand handles `fernsicht watch <job> [--every 10]`: a stream of
// milestone lines for humans (plain text, no cursor control).
func watchCommand(args []string) int {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	asJSON := fs.Bool("json", false, "Print each milestone as one JSON object per line.")
	every := fs.Int("every", 0, "Print a line each time progress crosses a multiple of this percent (default 10 on a terminal, else 25).")

	var refs []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return flagError("watch", fs, err)
		}
		if fs.NArg() == 0 {
			break
		}
		refs = append(refs, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if len(refs) != 1 {
		return usageError("watch", errors.New("want exactly one job (ID, name or last)"))
	}
	if *every == 0 {
		*every = defaultWatchEveryFor(term.IsTerminal(int(os.Stdout.Fd())))
	}
	if *every < 1 || *every > 100 {
		return usageError("watch", errors.New("--every must be between 1 and 100"))
	}
	c, err := loadConfig(*config)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: config load: %v\n", err)
		return job.ExitUsage
	}
	st, err := openStore(*stateDir, c)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return job.ExitUsage
	}
	rec, err := st.Resolve(refs[0])
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: no job %q\n", refs[0])
		return job.ExitUsage
	}
	return watchJobAs(st, rec, *every, os.Stdout, *asJSON)
}

// watchLine is one milestone of `watch --json`; message is the text
// line's words.
type watchLine struct {
	T          time.Time `json:"t"`
	Job        int       `json:"job"`
	Event      string    `json:"event"`
	Name       string    `json:"name,omitempty"`
	Percent    *int      `json:"percent,omitempty"`
	N          int       `json:"n,omitempty"`
	Total      int       `json:"total,omitempty"`
	Unit       string    `json:"unit,omitempty"`
	EtaSec     *float64  `json:"eta_sec,omitempty"`
	Label      string    `json:"label,omitempty"`
	Line       int64     `json:"line,omitempty"`
	Text       string    `json:"text,omitempty"`
	State      string    `json:"state,omitempty"`
	ExitCode   *int      `json:"exit_code,omitempty"`
	ElapsedSec *float64  `json:"elapsed_sec,omitempty"`
	Message    string    `json:"message"`
}

// watchJob prints text milestones; see watchJobAs.
func watchJob(st *job.Store, rec *job.Record, every int, w io.Writer) int {
	return watchJobAs(st, rec, every, w, false)
}

// watchJob prints one milestone line per event of rec until the job ends
// (returns CodeFor of the final record, marking it seen), is lost (prints
// LOST, returns 2) or the process is interrupted (returns 130). A job
// that ended without an end event (e.g. its supervisor never started)
// is reported by its final digest.
func watchJobAs(st *job.Store, rec *job.Record, every int, w io.Writer, asJSON bool) int {
	if every < 1 {
		every = defaultWatchEvery
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	id := rec.ID
	name := rec.DisplayName()
	var lost, terminal atomic.Bool
	// Snapshot test-tunable globals so the goroutine never reads them.
	checkEvery := lostCheckEvery
	pollEvery := job.PollInterval
	go func() {
		t := time.NewTicker(checkEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				cur, err := st.Read(id)
				if err != nil {
					continue
				}
				a := assessNow(*cur)
				if a.State == job.StateLost {
					lost.Store(true)
					cancel()
					return
				}
				if a.State.Terminal() {
					// Normally the end event is already in events.jsonl;
					// give the follower time to reach it first.
					select {
					case <-ctx.Done():
						return
					case <-time.After(2 * pollEvery):
					}
					terminal.Store(true)
					cancel()
					return
				}
			}
		}
	}()

	var (
		first   = true
		started = rec.StartedAt
		baseT   time.Time
		baseF   float64
		lastBkt int
		unit    string
		ended   bool
	)
	line := func(t time.Time, ev watchLine, format string, a ...any) {
		msg := fmt.Sprintf(format, a...)
		if asJSON {
			ev.T, ev.Job, ev.Message = t, id, msg
			b, _ := json.Marshal(ev)
			fmt.Fprintln(w, string(b))
			return
		}
		fmt.Fprintf(w, "%s job %d  %s\n", t.Local().Format("15:04:05"), id, msg)
	}
	err := job.FollowEvents(ctx, st.JobDir(id)+"/events.jsonl", pollEvery, func(ev job.Event) bool {
		if first {
			first = false
			if started.IsZero() {
				started = ev.T
			}
			line(ev.T, watchLine{Event: "start", Name: rec.Name}, "started %q", name)
		}
		switch ev.Type {
		case "progress":
			if ev.Fraction == nil {
				break
			}
			f := *ev.Fraction
			pct := int(f*100 + 1e-9)
			if pct > 100 {
				pct = 100
			}
			bkt := pct / every
			if bkt < lastBkt {
				// Progress regressed (a new phase): start over.
				lastBkt = 0
				baseT = time.Time{}
			}
			if baseT.IsZero() {
				baseT, baseF = ev.T, f
			}
			if bkt <= lastBkt {
				break
			}
			lastBkt = bkt
			if unit == "" {
				if cur, err := st.Read(id); err == nil && cur.Progress != nil {
					unit = cur.Progress.Unit
				}
			}
			wl := watchLine{Event: "progress", Percent: &pct, N: ev.N, Total: ev.Total, Unit: unit}
			s := fmt.Sprintf("%d%%", pct)
			if ev.Total > 0 {
				s += fmt.Sprintf(" (%s/%s", job.FormatCount(ev.N), job.FormatCount(ev.Total))
				if unit != "" {
					s += " " + unit
				}
				s += ")"
			}
			if el := ev.T.Sub(baseT); f > baseF && f < 1 && el > 0 {
				rem := time.Duration(float64(el) * (1 - f) / (f - baseF))
				if rem >= time.Second {
					s += " · ETA " + job.FormatDuration(rem)
					eta := rem.Seconds()
					wl.EtaSec = &eta
				}
			}
			line(ev.T, wl, "%s", s)
		case "task_start":
			lastBkt = 0
			baseT = time.Time{}
			line(ev.T, watchLine{Event: "task_start", Label: ev.Label}, "task %q", ev.Label)
		case "error":
			line(ev.T, watchLine{Event: "error", Line: ev.Line, Text: truncateWatch(ev.Text)}, "error L%d: %s", ev.Line, truncateWatch(ev.Text))
		case "stall":
			if cur, err := st.Read(id); err == nil && cur.StallWindowSec > 0 {
				win := job.FormatDuration(time.Duration(cur.StallWindowSec * float64(time.Second)))
				line(ev.T, watchLine{Event: "stall"}, "STALLED · no progress for %s", win)
			} else {
				line(ev.T, watchLine{Event: "stall"}, "STALLED")
			}
		case "busy_silent":
			quiet := "a long time"
			if cur, err := st.Read(id); err == nil && cur.BusySilentAfterSec > 0 {
				quiet = job.FormatDuration(time.Duration(cur.BusySilentAfterSec * float64(time.Second)))
			}
			line(ev.T, watchLine{Event: "busy_silent"}, "BUSY, SILENT · no output for %s, CPU busy: check fernsicht logs %d", quiet, id)
		case "resume":
			line(ev.T, watchLine{Event: "resume"}, "resumed")
		case "end":
			ended = true
			el := ev.T.Sub(started).Seconds()
			wl := watchLine{Event: "end", State: ev.State, ExitCode: ev.ExitCode, ElapsedSec: &el}
			switch {
			case ev.State == string(job.StateSucceeded):
				line(ev.T, wl, "succeeded · took %s", job.FormatDuration(ev.T.Sub(started)))
			case ev.State == string(job.StateFailed):
				code := 1
				if ev.ExitCode != nil {
					code = *ev.ExitCode
				}
				line(ev.T, wl, "FAILED (exit %d)", code)
			default:
				line(ev.T, wl, "canceled")
			}
			return true
		}
		return false
	})
	if ended {
		final, rerr := st.Read(id)
		if rerr != nil {
			final = rec
		}
		_ = st.MarkSeen(id)
		return job.CodeFor(*final)
	}
	if lost.Load() {
		line(time.Now(), watchLine{Event: "lost", State: string(job.StateLost)}, "LOST")
		return job.ExitCanceledOrLost
	}
	if terminal.Load() {
		final := rec
		if cur, err := st.Read(id); err == nil {
			final = cur
		}
		a := readerView(st, *final)
		if asJSON {
			wl := watchLine{Event: "end", State: string(a.State), ElapsedSec: &a.ElapsedSec}
			if a.Exit != nil {
				wl.ExitCode = &a.Exit.Code
			}
			line(time.Now(), wl, "%s", job.FirstLine(job.Digest(a, localHost(), time.Now())))
		} else {
			printDigest(w, a)
		}
		_ = st.MarkSeen(id)
		return job.CodeFor(a)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: watch: %v\n", err)
		return job.ExitUsage
	}
	return 130
}

func truncateWatch(s string) string {
	s = strings.TrimRight(s, "\r\n")
	if r := []rune(s); len(r) > watchLineMax {
		return string(r[:watchLineMax])
	}
	return s
}
