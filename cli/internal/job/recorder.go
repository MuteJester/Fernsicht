package job

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/parse"
)

const (
	tailLines        = 20
	lineMax          = 300
	progressMinStep  = 0.01
	progressMinEvery = 30 * time.Second
	writeMinGap      = time.Second
	heartbeatEvery   = 15 * time.Second
	spawnFailCode    = 254
)

// RecorderOptions configures a Recorder.
type RecorderOptions struct {
	Store         *Store
	Record        *Record
	LogCap        int64
	StallAfter    time.Duration
	ErrorPatterns []*regexp.Regexp
	Now           func() time.Time
	ErrLog        io.Writer
	// OnStall, if set, is called (in its own goroutine, with a copy of
	// the record without its output) each time the job turns stalled.
	OnStall func(Record)
	// OnBusySilent, if set, is called (like OnStall) the first time the
	// job turns busy-silent; once per job.
	OnBusySilent func(Record)
}

// Outcome is how the wrapped command ended.
type Outcome struct {
	ExitCode int
	Signal   *int
	Canceled bool
	SpawnErr error
}

// Recorder turns ticks, output lines and lifecycle into job files. All
// methods are safe for concurrent use.
type Recorder struct {
	mu      sync.Mutex
	o       RecorderOptions
	rec     Record
	log     *LogWriter
	ev      *os.File
	tr      *Tracker
	sp      *ErrorSpotter
	tail    []string
	dirty   bool
	written bool
	lastW   time.Time
	warned  bool
	stalled bool
	// busySilent: the busy_silent event was emitted (once per job).
	busySilent bool

	haveProg bool
	progFrac float64
	progT    time.Time
}

// NewRecorder opens the job's log and event files.
func NewRecorder(o RecorderOptions) (*Recorder, error) {
	if o.Store == nil || o.Record == nil {
		return nil, fmt.Errorf("job: recorder needs a store and record")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.ErrLog == nil {
		o.ErrLog = os.Stderr
	}
	dir := o.Store.JobDir(o.Record.ID)
	lw, err := NewLogWriter(dir, o.LogCap)
	if err != nil {
		return nil, err
	}
	ef, err := os.OpenFile(filepath.Join(dir, eventsFile), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		lw.Close()
		return nil, fmt.Errorf("job: open events: %w", err)
	}
	return &Recorder{o: o, rec: *o.Record, log: lw, ev: ef, tr: NewTracker(),
		sp: NewErrorSpotter(o.ErrorPatterns)}, nil
}

func (r *Recorder) warn(err error) {
	if err == nil || r.warned {
		return
	}
	r.warned = true
	fmt.Fprintf(r.o.ErrLog, "[fernsicht] warn: job recording failed: %v; the command keeps running\n", err)
}

func (r *Recorder) emit(e Event) {
	if r.ev == nil {
		return
	}
	data, err := json.Marshal(e)
	if err == nil {
		_, err = r.ev.Write(append(data, '\n'))
	}
	r.warn(err)
}

// Started marks the job running with the child's pid.
func (r *Recorder) Started(pid int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.o.Now()
	r.rec.State, r.rec.PID = StateRunning, pid
	r.emit(Event{T: now, Type: "start"})
	r.flushLocked(true)
}

// OnTick records a progress tick.
func (r *Recorder) OnTick(tk parse.Tick) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.o.Now()
	if !r.tr.Observe(tk, now) {
		return
	}
	r.dirty = true
	p := r.tr.Snapshot()
	if p == nil {
		return
	}
	if r.haveProg && p.Fraction < r.progFrac {
		r.haveProg = false // the tracker re-baselined a restarted bar
	}
	if !r.haveProg || (p.Fraction-r.progFrac >= progressMinStep) || now.Sub(r.progT) >= progressMinEvery && p.Fraction > r.progFrac {
		f := p.Fraction
		r.emit(Event{T: now, Type: "progress", Fraction: &f, N: p.N, Total: p.Total})
		r.haveProg, r.progFrac, r.progT = true, p.Fraction, now
	}
}

// OnLifecycle handles start/end task markers; other events are ignored.
func (r *Recorder) OnLifecycle(m parse.MagicLine) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.o.Now()
	switch m.Event {
	case parse.MagicStart:
		r.tr.StartTask(m.Label, now)
		r.haveProg = false
		r.emit(Event{T: now, Type: "task_start", Label: m.Label})
	case parse.MagicEnd:
		r.emit(Event{T: now, Type: "task_end", Label: m.Label})
	default:
		return
	}
	r.dirty = true
}

// OnLine records one output line (boundary '\n' or '\r').
func (r *Recorder) OnLine(text string, boundary byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lineLocked(text, boundary)
}

func (r *Recorder) lineLocked(text string, boundary byte) {
	line, no, ok := r.log.Feed(text, boundary)
	if !ok {
		return
	}
	now := r.o.Now()
	r.rec.LastOutputAt = &now
	r.tail = append(r.tail, truncateRunes(line, lineMax))
	if len(r.tail) > tailLines {
		r.tail = r.tail[len(r.tail)-tailLines:]
	}
	if r.sp.Check(no, line) {
		r.emit(Event{T: now, Type: "error", Line: no, Text: truncateRunes(line, lineMax)})
	}
	r.dirty = true
}

func (r *Recorder) refresh(now time.Time) {
	r.rec.HeartbeatAt = now
	r.rec.Progress = r.tr.Snapshot()
	r.rec.Errors = r.sp.Errors()
	r.rec.Tail = append([]string(nil), r.tail...)
	r.rec.LogLines = r.log.Lines()
	r.rec.LogDroppedLines = r.log.Dropped()
	r.rec.StallWindowSec = r.tr.StallWindow(r.o.StallAfter).Seconds()
}

// Snapshot is a copy of the record as of the last flush, without its
// output lines.
func (r *Recorder) Snapshot() Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return alertCopy(r.rec)
}

// Usage records the job's processes' CPU use (percent of one core) and
// resident memory at t, and keeps the memory peak.
func (r *Recorder) Usage(t time.Time, cpuPercent float64, rss int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec.CPUPercent, r.rec.RSSBytes = cpuPercent, rss
	if rss > r.rec.RSSPeakBytes {
		r.rec.RSSPeakBytes = rss
	}
	r.dirty = true
}

// CPUBusy records that the job's processes were using CPU at t.
func (r *Recorder) CPUBusy(t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rec.CPUBusyAt = &t
	r.dirty = true
}

// Flush evaluates stall/resume and writes job.json (rate limited unless force).
func (r *Recorder) Flush(force bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.flushLocked(force)
}

func (r *Recorder) flushLocked(force bool) {
	now := r.o.Now()
	r.refresh(now)
	if r.rec.State == StateRunning {
		a := Assess(r.rec, now, Probe{Host: r.rec.Host})
		turnedStalled := a.Stalled && !r.stalled
		if turnedStalled {
			r.emit(Event{T: now, Type: "stall"})
		} else if !a.Stalled && r.stalled {
			r.emit(Event{T: now, Type: "resume"})
		}
		r.stalled = a.Stalled
		r.rec.Stalled, r.rec.ProgressStalled, r.rec.Busy, r.rec.BusySilent = a.Stalled, a.ProgressStalled, a.Busy, a.BusySilent
		r.rec.ElapsedSec, r.rec.QuietForSec = a.ElapsedSec, a.QuietForSec
		if turnedStalled && r.o.OnStall != nil {
			go r.o.OnStall(alertCopy(r.rec))
		}
		if a.BusySilent && !r.busySilent {
			r.busySilent = true
			r.emit(Event{T: now, Type: "busy_silent"})
			if r.o.OnBusySilent != nil {
				go r.o.OnBusySilent(alertCopy(r.rec))
			}
		}
	}
	since := now.Sub(r.lastW)
	if !(force || !r.written || (r.dirty && since >= writeMinGap) || since >= heartbeatEvery) {
		return
	}
	r.writeLocked()
}

func (r *Recorder) writeLocked() {
	r.warn(r.o.Store.Write(&r.rec))
	r.warn(r.log.Err())
	r.dirty, r.written, r.lastW = false, true, r.o.Now()
}

// Finish records the outcome, closes the log and writes the final record.
func (r *Recorder) Finish(o Outcome) Record {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.o.Now()
	r.lineLocked("", 0) // commit a pending \r-redraw line
	switch {
	case o.SpawnErr != nil:
		r.rec.State = StateFailed
		r.rec.Exit = &Exit{Code: spawnFailCode}
		r.rec.Error = o.SpawnErr.Error()
	case o.Canceled || r.o.Store.StopRequested(r.rec.ID):
		r.rec.State = StateCanceled
		r.rec.Exit = &Exit{Code: o.ExitCode, Signal: o.Signal}
	case o.ExitCode == 0:
		r.rec.State = StateSucceeded
		r.rec.Exit = &Exit{Code: 0, Signal: o.Signal}
	default:
		r.rec.State = StateFailed
		r.rec.Exit = &Exit{Code: o.ExitCode, Signal: o.Signal}
	}
	r.rec.EndedAt = &now
	r.rec.Stalled, r.rec.ProgressStalled, r.rec.Busy, r.rec.BusySilent = false, false, false, false
	code := r.rec.Exit.Code
	r.emit(Event{T: now, Type: "end", State: string(r.rec.State), ExitCode: &code})
	r.log.Close()
	r.refresh(now)
	r.rec.ElapsedSec = now.Sub(r.rec.StartedAt).Seconds()
	if r.rec.LastOutputAt != nil {
		r.rec.QuietForSec = now.Sub(*r.rec.LastOutputAt).Seconds()
	}
	r.writeLocked()
	// A reader may have marked the job seen while it only looked lost;
	// the recorded end is news, so it must be reported again.
	r.warn(r.o.Store.ClearSeen(r.rec.ID))
	r.ev.Close()
	r.ev = nil
	return r.rec
}

// alertCopy is rec for an alert: no output, and nothing shared with the
// recorder's live record.
func alertCopy(rec Record) Record {
	c := rec
	c.Tail, c.Errors = nil, nil
	c.Command = append([]string(nil), rec.Command...)
	if rec.Progress != nil {
		p := *rec.Progress
		c.Progress = &p
	}
	return c
}
