package main

import (
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// A lost job's age is how long ago its supervisor was last heard from.
func TestBriefLineLostAgeFromHeartbeat(t *testing.T) {
	now := time.Unix(1e9, 0)
	rec := job.Record{ID: 4, Name: "x", State: job.StateLost,
		StartedAt: now.Add(-2 * time.Hour), HeartbeatAt: now.Add(-5 * time.Minute)}
	if got := briefLine(rec, now); !strings.Contains(got, "LOST 5m ago") || !strings.HasSuffix(got, "(unseen)") {
		t.Errorf("briefLine = %q", got)
	}
}

func TestBriefLineBusySilent(t *testing.T) {
	now := time.Unix(1e9, 0)
	rec := job.Record{ID: 9, Name: "sim", State: job.StateRunning, Busy: true, BusySilent: true,
		StartedAt: now.Add(-2 * time.Hour), HeartbeatAt: now}
	if got := briefLine(rec, now); !strings.HasPrefix(got, `job 9 "sim" BUSY, SILENT 2h`) {
		t.Errorf("briefLine = %q", got)
	}
	if got := lsStateWord(rec); got != "busy, silent" {
		t.Errorf("ls state %q", got)
	}
}
