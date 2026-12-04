package notify

import (
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

func wakeRec(state job.State, code int) job.Record {
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	return job.Record{
		ID: 7, Name: "train", State: state, Command: []string{"python", "secret-arg.py"},
		StartedAt: start, ElapsedSec: 3723, Exit: &job.Exit{Code: code},
		Tail: []string{"loss 0.1 tail-output"},
	}
}

func TestWakeText(t *testing.T) {
	cases := []struct {
		e    Event
		want string
	}{
		{Event{Kind: KindEnd, Job: wakeRec(job.StateSucceeded, 0)},
			`fernsicht: job 7 (train) succeeded after 1h2m. Details: fernsicht status 7`},
		{Event{Kind: KindEnd, Job: wakeRec(job.StateFailed, 3)},
			`fernsicht: job 7 (train) failed (exit 3) after 1h2m. Details: fernsicht status 7; error lines: fernsicht logs 7 --errors`},
		{Event{Kind: KindEnd, Job: wakeRec(job.StateCanceled, 143)},
			`fernsicht: job 7 (train) canceled after 1h2m. Details: fernsicht status 7`},
	}
	for _, c := range cases {
		if got := WakeText(c.e); got != c.want {
			t.Errorf("WakeText =\n%s\nwant\n%s", got, c.want)
		}
	}
	r := wakeRec(job.StateRunning, 0)
	r.Exit = nil
	r.QuietForSec = 1200
	stall := WakeText(Event{Kind: KindStall, Job: r})
	want := `fernsicht: job 7 (train) looks stalled: no output for 20m. Check: fernsicht status 7; stop it with: fernsicht stop 7`
	if stall != want {
		t.Errorf("stall WakeText =\n%s\nwant\n%s", stall, want)
	}
	for _, s := range []string{stall, WakeText(cases[1].e)} {
		if strings.Contains(s, "secret-arg") || strings.Contains(s, "tail-output") || strings.Contains(s, "\n") {
			t.Errorf("wake text leaks the command or output: %q", s)
		}
	}
}

// On Windows an npm-installed codex is a .cmd run through cmd.exe: the
// message must hold no character cmd.exe acts on.
func TestWakeTextIsShellInert(t *testing.T) {
	r := wakeRec(job.StateFailed, 1)
	r.Name = `a & calc | b > c %PATH% ^ "q" !x! <y> (z)`
	for _, e := range []Event{{Kind: KindEnd, Job: r}, {Kind: KindStall, Job: r}} {
		got := WakeText(e)
		if strings.ContainsAny(got, "&|<>^%!\"\n\r") {
			t.Errorf("WakeText holds a shell metacharacter: %q", got)
		}
	}
}

func TestWakeTextStalledBar(t *testing.T) {
	r := wakeRec(job.StateRunning, 0)
	r.Exit, r.ProgressStalled = nil, true
	at := time.Date(2026, 1, 1, 13, 0, 0, 0, time.UTC)
	r.Progress = &job.Progress{Fraction: 0.4, UpdatedAt: at.Add(-15 * time.Minute)}
	if got := WakeText(Event{Kind: KindStall, Job: r, At: at}); !strings.Contains(got, "no progress for 15m") {
		t.Errorf("WakeText = %q", got)
	}
}
