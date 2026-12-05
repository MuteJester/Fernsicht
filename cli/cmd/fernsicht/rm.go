package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// supervisorExitWait bounds how long rm waits, after the job ended, for
// its supervisor to finish its end alerts and exit.
const supervisorExitWait = 10 * time.Second

// rmCommand handles `fernsicht rm <job...>`: it deletes each job's
// files. A running job is stopped first (as `stop` does) and removed
// once it ended and its supervisor exited; one that does not stop is
// kept. Job numbers are not reused.
func rmCommand(args []string) int {
	fs := flag.NewFlagSet("rm", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	refs, err := parseInterspersed(fs, args)
	if err != nil {
		return flagError("rm", fs, err)
	}
	if len(refs) == 0 {
		return usageError("rm", errors.New("want one or more jobs (ID, name or last)"))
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
	code := 0
	worse := func(c int) {
		if code == 0 || c == job.ExitUsage {
			code = c
		}
	}
	for _, ref := range refs {
		rec, err := st.Resolve(ref)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[fernsicht] error: no job %q\n", ref)
			worse(job.ExitUsage)
			continue
		}
		stopped := false
		if a := assessNow(*rec); !a.State.Terminal() {
			last, err := stopAndWait(st, rec)
			if err != nil || !last.State.Terminal() {
				fmt.Fprintf(os.Stderr, "[fernsicht] error: job %d did not stop within 15s; kept it (try again, or look: fernsicht status %d)\n", rec.ID, rec.ID)
				worse(1)
				continue
			}
			stopped = true
		}
		waitSupervisorExit(*rec)
		if err := st.Remove(rec.ID); err != nil {
			fmt.Fprintf(os.Stderr, "[fernsicht] error: remove job %d: %v\n", rec.ID, err)
			worse(1)
			continue
		}
		msg := fmt.Sprintf("removed job %d %q", rec.ID, rec.DisplayName())
		if stopped {
			msg += " (stopped it first)"
		}
		fmt.Println(msg)
	}
	return code
}

// waitSupervisorExit gives a just-ended job's supervisor time to send
// its end alerts and exit before its files go away.
func waitSupervisorExit(rec job.Record) {
	p := job.LocalProbe()
	if rec.SupervisorPID <= 0 || rec.Host != p.Host || p.PIDAlive == nil {
		return
	}
	deadline := time.Now().Add(supervisorExitWait)
	for p.PIDAlive(rec.SupervisorPID) && time.Now().Before(deadline) {
		time.Sleep(stopPollEvery)
	}
}
