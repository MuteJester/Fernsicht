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
