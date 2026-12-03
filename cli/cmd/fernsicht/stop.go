package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"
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

	// Flags may come before or after the job reference.
	var refs []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return usageError("stop", err)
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

	if err := st.RequestStop(rec.ID); err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: request stop: %v\n", err)
		return 1
	}
	deadline := time.Now().Add(stopWait)
	last := assessNow(*rec)
	for time.Now().Before(deadline) {
		time.Sleep(stopPollEvery)
		if cur, err := st.Read(rec.ID); err == nil {
			last = assessNow(*cur)
			if last.State.Terminal() {
				printDigest(os.Stdout, last)
				_ = st.MarkSeen(last.ID)
				return 0
			}
		}
	}
	printDigest(os.Stdout, last)
	fmt.Fprintf(os.Stderr, "[fernsicht] warn: job %d did not stop within 15s\n", rec.ID)
	return 1
}

// usageError prints a one-line usage error for cmd and returns 64.
func usageError(cmd string, err error) int {
	fmt.Fprintf(os.Stderr, "[fernsicht] error: %s: %v\n", cmd, err)
	fmt.Fprintf(os.Stderr, "Usage: fernsicht %s [--state-dir DIR] <job>\n", cmd)
	return 64
}
