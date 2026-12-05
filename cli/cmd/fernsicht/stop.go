package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/card"
	"github.com/MuteJester/fernsicht/cli/internal/job"
)

const (
	stopWait      = 15 * time.Second
	stopPollEvery = 200 * time.Millisecond
)

// stopCommand handles `fernsicht stop [--state-dir D] [--config F] <job>`:
// it asks the job's supervisor to stop the command and waits for the
// job to end.
func stopCommand(args []string) int {
	fs := flag.NewFlagSet("stop", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	reason := fs.String("reason", "", "Why: written as a note on the job's card.")

	// Flags may come before or after the job reference.
	var refs []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return flagError("stop", fs, err)
		}
		if fs.NArg() == 0 {
			break
		}
		refs = append(refs, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if len(refs) != 1 {
		return usageError("stop", errors.New("want exactly one job (ID, name or last)"))
	}
	ref := refs[0]

	c, err := loadConfig(*config)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: config load: %v\n", err)
		return 64
	}
	st, err := openStore(*stateDir, c)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return 64
	}
	rec, err := st.Resolve(ref)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: no job %q\n", ref)
		return 64
	}
	if a := assessNow(*rec); a.State.Terminal() {
		printDigest(os.Stdout, a)
		_ = st.MarkSeen(a.ID)
		return 0
	}

	// A bad reason refuses the stop; a full notes file does not.
	note := "stopped"
	if *reason != "" {
		note += ": " + *reason
	}
	l := cardLimits(c)
	if err := card.Validate("reason", note, l.Note); err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return 2
	}
	if err := card.AddNote(st.JobDir(rec.ID), card.Note{At: time.Now(), By: card.WhoFromEnv(os.Getenv), Text: note}, l); err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] warn: stop note not written: %v\n", err)
	}
	last, err := stopAndWait(st, rec)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: request stop: %v\n", err)
		return 1
	}
	printDigest(os.Stdout, last)
	if !last.State.Terminal() {
		fmt.Fprintf(os.Stderr, "[fernsicht] warn: job %d did not stop within 15s\n", rec.ID)
		return 1
	}
	_ = st.MarkSeen(last.ID)
	return 0
}

// stopAndWait asks rec's supervisor to stop the job and waits up to
// stopWait for it to end (the supervisor sends SIGKILL 10s after
// SIGTERM). It returns the last assessed record.
func stopAndWait(st *job.Store, rec *job.Record) (job.Record, error) {
	if err := st.RequestStop(rec.ID); err != nil {
		return assessNow(*rec), err
	}
	deadline := time.Now().Add(stopWait)
	last := assessNow(*rec)
	for time.Now().Before(deadline) {
		time.Sleep(stopPollEvery)
		if cur, err := st.Read(rec.ID); err == nil {
			last = assessNow(*cur)
			if last.State.Terminal() {
				break
			}
		}
	}
	return last, nil
}
