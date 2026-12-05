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

	"github.com/MuteJester/fernsicht/cli/internal/cpu"
	"github.com/MuteJester/fernsicht/cli/internal/job"
	"github.com/MuteJester/fernsicht/cli/internal/notify"
	"github.com/MuteJester/fernsicht/cli/internal/parse"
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

	// busyShare is the share of one core above which a sample counts
	// the job as computing.
	busyShare = 0.05
)

// sampleEvery is the CPU sampling period: a quarter of the stall
// window, between 250 ms and 15 s.
func sampleEvery(stallAfter time.Duration) time.Duration {
	d := stallAfter / 4
	if d < 250*time.Millisecond {
		d = 250 * time.Millisecond
	}
	if d > 15*time.Second {
		d = 15 * time.Second
	}
	return d
}

// sampleCPU marks the job busy whenever its processes used at least
// busyShare of a core since the previous sample. It is best effort: on
// the first error it warns once and stops, and stall detection falls
// back to output and progress alone.
func sampleCPU(done <-chan struct{}, pids <-chan int, treeUsage func(int) (time.Duration, int64, error),
	busy func(time.Time), usage func(at time.Time, cpuPercent float64, rss int64), every time.Duration, errLog io.Writer) {
	var pid int
	select {
	case <-done:
		return
	case pid = <-pids:
	}
	prev, rss, err := treeUsage(pid)
	prevAt := time.Now()
	if err != nil {
		fmt.Fprintf(errLog, "[fernsicht] warn: CPU sampling unavailable (%v); stall detection uses output only\n", err)
		return
	}
	usage(prevAt, 0, rss)
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-done:
			return
		case <-t.C:
			cur, rss, err := treeUsage(pid)
			now := time.Now()
			if err != nil {
				fmt.Fprintf(errLog, "[fernsicht] warn: CPU sampling stopped (%v); stall detection uses output only\n", err)
				return
			}
			// A busy child that exited takes its time with it: the sum
			// can go down. Only a rise counts.
			used := cur - prev
			if used < 0 {
				used = 0
			}
			if wall := now.Sub(prevAt); wall > 0 {
				usage(now, 100*float64(used)/float64(wall), rss)
				if used > 0 && float64(used) >= busyShare*float64(wall) {
					busy(now)
				}
			}
			prev, prevAt = cur, now
		}
	}
}

// Options configures Run.
type Options struct {
	Store         *job.Store
	Record        *job.Record
	Wrap          wrap.Options
	StallAfter    time.Duration
	ErrorPatterns []*regexp.Regexp
	LogCap        int64
	ErrLog        io.Writer
	// Alerts sends the job's stall and end alerts; nil sends none.
	Alerts *notify.Plan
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
		OnStall:       o.Alerts.Stall,
		OnBusySilent:  o.Alerts.BusySilent,
	})
	if err != nil {
		return *o.Record, wrap.Result{}, fmt.Errorf("%w: %v", ErrRecorder, err)
	}

	var configured []notify.Channel
	if o.Alerts != nil {
		configured = o.Alerts.Configured
	}
	eng := newEngine(o.Store.JobDir(o.Record.ID), rec.Snapshot, followerSend(configured), o.ErrLog)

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
		eng.Line(text)
		if userLine != nil {
			userLine(text, boundary)
		}
	}
	pids := make(chan int, 1)
	w.OnStart = func(pid int) {
		rec.Started(pid)
		select {
		case pids <- pid:
		default:
		}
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
	wg.Add(3)
	go func() {
		defer wg.Done()
		sampleCPU(done, pids, cpu.TreeUsage, rec.CPUBusy, rec.Usage, sampleEvery(o.StallAfter), o.ErrLog)
	}()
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
				eng.Tick(rec.Snapshot())
			}
		}
	}()

	res, runErr := wrap.Run(ctx, w)
	// The command is gone: give Ctrl-C back to the default handler so a
	// slow alert below can still be interrupted.
	signal.Stop(sigCh)

	// R13: the Recorder has no post-Finish guard, so both goroutines
	// must be gone before Finish.
	close(done)
	wg.Wait()

	final := o.Store.WithMarkers(rec.Finish(outcome(res, runErr)))

	// Followers and alerts are told at once; neither waits on the other.
	var told sync.WaitGroup
	told.Add(1)
	go func() { defer told.Done(); eng.End(final) }()
	o.Alerts.End(final)
	told.Wait()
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
