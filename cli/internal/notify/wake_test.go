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
			`fernsicht: job 7 "train" succeeded after 1h2m. Details: fernsicht status 7`},
		{Event{Kind: KindEnd, Job: wakeRec(job.StateFailed, 3)},
			`fernsicht: job 7 "train" failed (exit 3) after 1h2m. Details: fernsicht status 7; error lines: fernsicht logs 7 --errors`},
		{Event{Kind: KindEnd, Job: wakeRec(job.StateCanceled, 143)},
			`fernsicht: job 7 "train" canceled after 1h2m. Details: fernsicht status 7`},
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
	want := `fernsicht: job 7 "train" looks stalled: no progress for 20m. Check: fernsicht status 7; stop it with: fernsicht stop 7`
	if stall != want {
		t.Errorf("stall WakeText =\n%s\nwant\n%s", stall, want)
	}
	for _, s := range []string{stall, WakeText(cases[1].e)} {
		if strings.Contains(s, "secret-arg") || strings.Contains(s, "tail-output") || strings.Contains(s, "\n") {
			t.Errorf("wake text leaks the command or output: %q", s)
		}
	}
}
