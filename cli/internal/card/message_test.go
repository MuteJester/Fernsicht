package card

import (
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

func TestMessage(t *testing.T) {
	end := job.Record{ID: 4, Name: "train", State: job.StateSucceeded, ElapsedSec: 13260, Command: []string{"secret-cmd"}}
	failed := end
	failed.State, failed.Exit = job.StateFailed, &job.Exit{Code: 3}
	at := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	running := job.Record{ID: 4, Name: "train", State: job.StateRunning, ElapsedSec: 4200, HeartbeatAt: at,
		Progress: &job.Progress{Fraction: 0.52}}
	stalled := running
	stalled.Stalled, stalled.ProgressStalled = true, true
	stalled.Progress = &job.Progress{Fraction: 0.52, UpdatedAt: at.Add(-20 * time.Minute)}
	c := Card{Intent: Intent{WhenDone: "compare against exp2 & update fig"}}
	for _, tc := range []struct {
		rec   job.Record
		until string
		met   bool
		want  string
	}{
		{end, "done", true, "fernsicht: job 4 (train) succeeded after 3h41m · when done: compare against exp2 _ update fig · card: fernsicht card 4"},
		{failed, "done", true, "fernsicht: job 4 (train) failed (exit 3) after 3h41m · when done: compare against exp2 _ update fig · card: fernsicht card 4 · errors: fernsicht logs 4 --errors"},
		{end, "progress:0.5", false, "fernsicht: job 4 (train) succeeded after 3h41m before reaching 50% · when done:"},
		{end, "stalled", false, "succeeded after 3h41m without a stall ·"},
		{end, "match:loss=0\\.2", false, "succeeded after 3h41m without a line matching loss=0_.2 ·"},
		{running, "progress:0.5", true, "fernsicht: job 4 (train) reached 52% after 1h10m · when done:"},
		{running, "match:epoch 3", true, "fernsicht: job 4 (train) printed a line matching epoch 3 after 1h10m ·"},
		{stalled, "stalled", true, "fernsicht: job 4 (train) looks stalled: no progress for 20m · when done:"},
	} {
		got := Message(tc.rec, c, tc.until, tc.met)
		if !strings.Contains(got, tc.want) || strings.Contains(got, "secret-cmd") || strings.Contains(got, "\n") {
			t.Errorf("Message(%s, %s, %v) =\n%s\nwant it to contain\n%s", tc.rec.State, tc.until, tc.met, got, tc.want)
		}
	}
	if got := Message(end, Card{}, "done", true); strings.Contains(got, "when done") {
		t.Errorf("no when-done: %s", got)
	}
}
