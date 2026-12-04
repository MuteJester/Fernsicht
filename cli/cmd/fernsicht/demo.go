package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/supervisor"
)

// Hidden knobs of the demo worker (used by tests and `doctor`).
const (
	demoStepsEnv    = "FERNSICHT_DEMO_STEPS"
	demoIntervalEnv = "FERNSICHT_DEMO_INTERVAL_MS"

	defaultDemoSteps    = 30
	defaultDemoInterval = 2000 // ms
)

// demoCommand starts a detached 30-step demo job and watches it with the
// same logic as `fernsicht watch`.
func demoCommand(args []string) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Println("Usage: fernsicht demo\nRun a one-minute demo job in the background and watch it.\nCtrl-C stops watching, not the job.")
		return 0
	}
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "Usage: fernsicht demo")
		return 2
	}

	executable, err := os.Executable()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fernsicht: could not start demo: %v\n", err)
		return 1
	}
	s, code, ok := prepareRun("run", demoRunArgs(executable))
	if !ok {
		return code
	}
	st, err := openStore(s.flags.stateDir, s.config)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: job recording unavailable: %v\n", err)
		return 255
	}
	_, _ = st.Prune(s.retention, time.Now())
	rec := s.newRecord(0)
	rec.Label = "Fernsicht demo"
	if err := st.Create(rec); err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: job recording unavailable: %v\n", err)
		return 255
	}
	logPath := filepath.Join(st.JobDir(rec.ID), "supervisor.log")
	if _, err := supervisor.SpawnDetached(executable, superviseArgs(s, rec.ID, st.Dir), logPath); err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: could not start supervisor: %v\n", err)
		return 254
	}

	fmt.Printf("job %d started · %q — watching it (Ctrl-C stops watching, not the job)\n", rec.ID, rec.DisplayName())
	code = watchJob(st, rec, defaultWatchEvery, os.Stdout)
	if cur, err := st.Read(rec.ID); err == nil {
		fmt.Println()
		printDigest(os.Stdout, assessNow(*cur))
	}
	fmt.Println()
	fmt.Printf("Try: fernsicht ls · fernsicht status %d · fernsicht wait %d\n", rec.ID, rec.ID)
	return code
}

// runDemoWorker is the hidden `__demo-worker`: it prints parseable
// magic-prefix progress lines, N steps at a fixed interval.
func runDemoWorker() {
	steps := envInt(demoStepsEnv, defaultDemoSteps)
	interval := time.Duration(envInt(demoIntervalEnv, defaultDemoInterval)) * time.Millisecond
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	fmt.Printf("__fernsicht__ progress 0/%d steps\n", steps)
	for step := 1; step <= steps; step++ {
		<-ticker.C
		fmt.Printf("__fernsicht__ progress %d/%d steps\n", step, steps)
	}
}

// envInt reads a positive integer from the environment, else def.
func envInt(name string, def int) int {
	if n, err := strconv.Atoi(os.Getenv(name)); err == nil && n > 0 {
		return n
	}
	return def
}

// demoRunArgs are the run flags of the demo job. It never alerts or
// wakes an agent session, so the demo sends nothing anywhere even when
// alerts are set up or it runs inside Codex.
func demoRunArgs(executable string) []string {
	return []string{"-d", "--name", "demo", "--no-pty", "--no-notify", "--no-wake", "--", executable, "__demo-worker"}
}
