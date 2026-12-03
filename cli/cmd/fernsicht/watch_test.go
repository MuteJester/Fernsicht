package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

func TestWatchJobLost(t *testing.T) {
	st, err := job.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-10 * time.Minute)
	rec := &job.Record{Schema: 1, Name: "x", State: job.StateRunning, StartedAt: old, HeartbeatAt: old, Host: localHost()}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	lostCheckEvery = 50 * time.Millisecond
	defer func() { lostCheckEvery = 5 * time.Second }()
	var buf bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- watchJob(st, rec, 10, &buf) }()
	select {
	case code := <-done:
		if code != 2 || !strings.Contains(buf.String(), "LOST") {
			t.Fatalf("code %d out %q", code, buf.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("watchJob did not return for a lost job")
	}
}
