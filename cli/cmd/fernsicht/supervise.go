package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
	"github.com/MuteJester/fernsicht/cli/internal/supervisor"
)

// superviseCommand is the hidden `__supervise --job N --state-dir DIR
// [run flags] -- cmd...` started by `run -d` in its own session. Its
// stdout/stderr are the job's supervisor.log.
func superviseCommand(args []string) int {
	s, code, ok := prepareRun("__supervise", args)
	if !ok {
		return code
	}
	if s.flags.jobID <= 0 || s.flags.stateDir == "" {
		fmt.Fprintln(os.Stderr, "[fernsicht] error: __supervise needs --job and --state-dir")
		return 2
	}
	st, err := job.Open(s.flags.stateDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return 255
	}
	rec, err := st.Read(s.flags.jobID)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: job %d: %v\n", s.flags.jobID, err)
		return 64
	}
	rec.SupervisorPID = os.Getpid()
	rec.HeartbeatAt = time.Now()
	if err := st.Write(rec); err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] warn: job recording failed: %v\n", err)
	}

	devnull, err := os.Open(os.DevNull)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return 255
	}
	defer devnull.Close()

	w := s.wrapOptions()
	w.Stdin = devnull
	w.Stdout, w.Stderr = io.Discard, io.Discard // the log is captured via OnLine
	w.HideWindow = true                         // no console window on Windows
	// A pty keeps tools printing progress as they would on a terminal.
	// Windows has no pty support yet (wrap would warn and use pipes).
	if !s.flags.noPty && runtime.GOOS != "windows" {
		w.ForcePty, w.PtyCols, w.PtyRows = true, 200, 50
	}

	_, res, err := supervisor.Run(context.Background(), s.supervisorOptions(st, rec, w))
	if errors.Is(err, supervisor.ErrRecorder) {
		// Detached, nobody would see an unrecorded run, and readers
		// would call the job lost and rerun it. The command has not
		// started: mark the job failed (best effort) and give up; the
		// parent's startup loop reports it.
		now := time.Now()
		rec.State, rec.EndedAt = job.StateFailed, &now
		rec.Exit = &job.Exit{Code: 255}
		rec.Error = err.Error()
		_ = st.Write(rec)
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return 255
	}
	return mirrorExit(res, err)
}
