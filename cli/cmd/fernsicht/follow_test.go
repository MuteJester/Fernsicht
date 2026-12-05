package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/MuteJester/fernsicht/cli/internal/card"
	"github.com/MuteJester/fernsicht/cli/internal/job"
)

func TestRegisterFollowerJobEndedMeanwhile(t *testing.T) {
	dir := t.TempDir()
	f := card.Follower{By: card.Who{Kind: "terminal"}, Route: "command", Target: "true", Until: "done"}
	ended, err := registerFollower(dir, f, func() job.Record { return job.Record{ID: 1, State: job.StateSucceeded} })
	if err != nil || !ended {
		t.Fatalf("ended %v, err %v", ended, err)
	}
	if fol, _ := card.Followers(dir); len(fol) != 0 {
		t.Errorf("follower left registered: %+v", fol)
	}
	ended, err = registerFollower(dir, f, func() job.Record { return job.Record{ID: 1, State: job.StateRunning} })
	if err != nil || ended {
		t.Fatalf("running: ended %v, err %v", ended, err)
	}
	if fol, _ := card.Followers(dir); len(fol) != 1 {
		t.Errorf("followers %+v", fol)
	}
}

func TestPendingFollowersHiddenOnEndedJob(t *testing.T) {
	dir := t.TempDir()
	if err := card.AddFollower(dir, card.Follower{By: card.Who{Kind: "terminal"}, Route: "command", Target: "true", Until: "done"}); err != nil {
		t.Fatal(err)
	}
	if got := pendingFollowers(dir, job.Record{State: job.StateRunning}); len(got) != 1 {
		t.Errorf("running job: %+v", got)
	}
	if got := pendingFollowers(dir, job.Record{State: job.StateLost}); len(got) != 0 {
		t.Errorf("lost job still lists %+v", got)
	}
}

func TestCodexWakeNeedsPlainThread(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake codex is a shell script")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "codex"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("CODEX_THREAD_ID", "abc-123")
	if codexWake(false) == nil {
		t.Fatal("plain thread id: no wake")
	}
	t.Setenv("CODEX_THREAD_ID", "abc 123 & calc")
	if codexWake(false) != nil {
		t.Error("odd thread id still wakes")
	}
}
