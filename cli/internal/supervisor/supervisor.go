// Package supervisor runs one wrapped command as a recorded job: it
// wires the wrap layer's hooks into a job.Recorder, keeps job.json
// fresh, honours stop requests and records the outcome. The same code
// serves foreground `fernsicht run` and the detached `__supervise`
// process started by `fernsicht run -d`.
package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
	"github.com/MuteJester/fernsicht/cli/internal/parse"
	"github.com/MuteJester/fernsicht/cli/internal/webhook"
	"github.com/MuteJester/fernsicht/cli/internal/wrap"
)

// ErrRecorder is returned (wrapped) by Run when the job's files could
// not be opened. The command has not been started in that case, so the
// caller can decide to run it unrecorded (fail-open) or give up.
var ErrRecorder = errors.New("supervisor: job recording unavailable")

const (
	flushEvery    = time.Second
	stopPollEvery = 500 * time.Millisecond
	logFile       = "output.log"
)

// Options configures Run.
type Options struct {
	Store         *job.Store
	Record        *job.Record
	Wrap          wrap.Options
	StallAfter    time.Duration
	ErrorPatterns []*regexp.Regexp
	LogCap        int64
	ErrLog        io.Writer
	Webhook       string
}

// Run supervises o.Wrap as job o.Record and returns the final record,
// the wrap result and wrap's error (or an ErrRecorder-wrapped error if
// recording could not start).
func Run(ctx context.Context, o Options) (job.Record, wrap.Result, error) {
	if o.ErrLog == nil {
		o.ErrLog = os.Stderr
	}
	if o.Record.LogPath == "" {
		o.Record.LogPath = filepath.Join(o.Store.JobDir(o.Record.ID), logFile)
	}
	rec, err := job.NewRecorder(job.RecorderOptions{
		Store:         o.Store,
		Record:        o.Record,
		LogCap:        o.LogCap,
		StallAfter:    o.StallAfter,
		ErrorPatterns: o.ErrorPatterns,
		ErrLog:        o.ErrLog,
	})
	if err != nil {
		return *o.Record, wrap.Result{}, fmt.Errorf("%w: %v", ErrRecorder, err)
	}

	w := o.Wrap
	w.JobID = strconv.Itoa(o.Record.ID)
	userTick, userLife, userLine, userStart := w.OnTick, w.OnLifecycle, w.OnLine, w.OnStart
	w.OnTick = func(t parse.Tick) {
		rec.OnTick(t)
		if userTick != nil {
			userTick(t)
		}
	}
	w.OnLifecycle = func(m parse.MagicLine) {
		rec.OnLifecycle(m)
		if userLife != nil {
			userLife(m)
		}
	}
	w.OnLine = func(text string, boundary byte) {
		rec.OnLine(text, boundary)
		if userLine != nil {
			userLine(text, boundary)
		}
	}
	w.OnStart = func(pid int) {
		rec.Started(pid)
		if userStart != nil {
			userStart(pid)
		}
	}

	sigCh := make(chan os.Signal, 4)
	signal.Notify(sigCh, wrap.DefaultSignals()...)
	defer signal.Stop(sigCh)
	w.SignalSource = sigCh

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { // stop requests → SIGTERM, once
		defer wg.Done()
		t := time.NewTicker(stopPollEvery)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				if o.Store.StopRequested(o.Record.ID) {
					select {
					case sigCh <- syscall.SIGTERM:
					case <-done:
					}
					return
				}
			}
		}
	}()
	go func() { // keep job.json and the heartbeat fresh
		defer wg.Done()
		t := time.NewTicker(flushEvery)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				rec.Flush(false)
			}
		}
	}()

	res, runErr := wrap.Run(ctx, w)
	// The command is gone: give Ctrl-C back to the default handler so a
	// slow webhook below can still be interrupted.
	signal.Stop(sigCh)

	// R13: the Recorder has no post-Finish guard, so both goroutines
	// must be gone before Finish.
	close(done)
	wg.Wait()

	final := o.Store.WithMarkers(rec.Finish(outcome(res, runErr)))

	if o.Webhook != "" {
		wctx, cancel := context.WithTimeout(context.Background(), webhook.DefaultTimeout)
		err := webhook.New().Send(wctx, o.Webhook, webhook.Payload{Event: "job_end", Job: final})
		cancel()
		if err != nil {
			fmt.Fprintf(o.ErrLog, "[fernsicht] warn: webhook POST failed: %v\n", err)
		}
	}
	return final, res, runErr
}

// outcome maps wrap.Run's result and error to a job.Outcome.
func outcome(res wrap.Result, err error) job.Outcome {
	if err != nil && errors.Is(err, wrap.ErrSpawnFailed) {
		return job.Outcome{SpawnErr: err}
	}
	out := job.Outcome{ExitCode: res.ExitCode, Canceled: res.Canceled}
	if res.Signal != 0 {
		sig := res.Signal
		out.Signal = &sig
	}
	return out
}
