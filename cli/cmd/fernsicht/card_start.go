package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/card"
	"github.com/MuteJester/fernsicht/cli/internal/cfg"
	"github.com/MuteJester/fernsicht/cli/internal/job"
	"github.com/MuteJester/fernsicht/cli/internal/notify"
)

// cardLimits are the [cards] limits of conf (defaults when nil).
func cardLimits(conf *cfg.File) card.Limits {
	if conf == nil {
		return card.DefaultLimits()
	}
	return card.LimitsFrom(conf.Cards)
}

// validateIntent checks --goal, --expect and --when-done before
// anything starts, so a refused card never leaves a job behind.
func (s *runSetup) validateIntent() error {
	l := cardLimits(s.config)
	for _, f := range []struct {
		name, text string
		max        int
	}{{"goal", s.flags.goal, l.Goal}, {"expect", s.flags.expect, l.Expect}, {"when-done", s.flags.whenDone, l.WhenDone}} {
		if err := card.Validate(f.name, f.text, f.max); err != nil {
			return err
		}
	}
	return nil
}

// writeStartCard records who started rec, why and from where. It is
// best effort: a job without a card still runs.
func (s *runSetup) writeStartCard(st *job.Store, rec *job.Record, detached bool) {
	c := card.Card{
		Intent:    card.Intent{Goal: s.flags.goal, Expect: s.flags.expect, WhenDone: s.flags.whenDone},
		StartedBy: card.WhoFromEnv(os.Getenv),
		StartedAt: rec.StartedAt,
	}
	var wake notify.Channel
	if detached {
		wake = codexWake(s.flags.noWake)
	}
	c.Alerts = alertsSummary(s.alerts, wake)
	if err := card.Write(st.JobDir(rec.ID), c); err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] warn: job card not written: %v\n", err)
	}
}

// addGitFacts adds the git branch, commit and dirtiness of rec's folder
// to its card in the background, so a slow repository never delays the
// command's start. The returned func waits for it (each git call is
// bounded by 2 s).
func addGitFacts(st *job.Store, rec *job.Record) (wait func()) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		branch, commit, dirty := gitFacts(rec.Cwd)
		if commit == "" {
			return
		}
		dir := st.JobDir(rec.ID)
		c, err := card.Read(dir)
		if err != nil {
			return
		}
		c.GitBranch, c.GitCommit, c.GitDirty = branch, commit, dirty
		_ = card.Write(dir, c)
	}()
	return func() { <-done }
}

// gitFacts reads dir's branch, short commit and dirtiness, each within
// 2 seconds; empty when dir is not a repository or git is missing.
func gitFacts(dir string) (branch, commit string, dirty bool) {
	git := func(args ...string) (string, bool) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		// --no-optional-locks: never take .git/index.lock away from a
		// commit running at the same time.
		cmd := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "-C", dir}, args...)...)
		cmd.WaitDelay = time.Second
		out, err := cmd.Output()
		return strings.TrimSpace(string(out)), err == nil
	}
	commit, ok := git("rev-parse", "--short", "HEAD")
	if !ok {
		return "", "", false
	}
	branch, _ = git("rev-parse", "--abbrev-ref", "HEAD")
	st, ok := git("status", "--porcelain")
	return branch, commit, ok && st != ""
}

// alertsSummary describes the alerts and wake a job sends, for its
// card: e.g. "ntfy, desktop (failed, stalled, succeeded) · on-end
// command · wake codex 7b1e22aa (end, first stall)".
func alertsSummary(p *notify.Plan, wake notify.Channel) string {
	var parts []string
	if p != nil && !p.Silence && len(p.Configured) > 0 {
		var names, on []string
		for _, c := range p.Configured {
			names = append(names, c.Name())
		}
		for e, yes := range p.On {
			if yes {
				on = append(on, e)
			}
		}
		sort.Strings(on)
		parts = append(parts, strings.Join(names, ", ")+" ("+strings.Join(on, ", ")+")")
	}
	if p != nil && len(p.Explicit) > 0 {
		parts = append(parts, "on-end command")
	}
	if wake != nil {
		parts = append(parts, "wake "+card.WhoFromEnv(os.Getenv).String()+" (end, first stall, busy-silent)")
	}
	return strings.Join(parts, " · ")
}
