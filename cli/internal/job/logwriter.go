package job

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// DefaultLogCap is the default per-job log size cap.
const DefaultLogCap = 50 << 20

const headFile = "output.log"

type tailSeg struct {
	first int64
	name  string
}

// LogWriter writes the collapsed, capped job output log: a head file
// (output.log) plus at most two rolling tail segments.
type LogWriter struct {
	mu      sync.Mutex
	dir     string
	cap     int64
	head    *os.File
	headSz  int64
	headEnd int64 // last line number in the head
	tail    *os.File
	tailSz  int64
	segs    []tailSeg
	lines   int64
	dropped int64
	pending string
	hasPend bool
	closed  bool
	err     error // first write/rotate error (sticky)
}

// NewLogWriter creates (truncating) output.log in dir.
func NewLogWriter(dir string, capBytes int64) (*LogWriter, error) {
	if capBytes <= 0 {
		capBytes = DefaultLogCap
	}
	f, err := os.OpenFile(filepath.Join(dir, headFile), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("job: open log: %w", err)
	}
	return &LogWriter{dir: dir, cap: capBytes, head: f}, nil
}

func sanitise(s string) string {
	s = strings.ToValidUTF8(s, "�")
	return strings.ReplaceAll(s, "\x00", "�")
}

// Feed processes one OnLine callback. It returns the committed line, its
// number and committed=true when a line was written.
func (w *LogWriter) Feed(text string, boundary byte) (string, int64, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if boundary == '\r' {
		if text != "" {
			w.pending, w.hasPend = text, true
		}
		return "", 0, false
	}
	var out string
	commit := true
	switch {
	case text != "":
		out = text
	case w.hasPend:
		out = w.pending
	default:
		commit = false
	}
	w.pending, w.hasPend = "", false
	if !commit {
		return "", 0, false
	}
	out = sanitise(out)
	w.lines++
	w.write(out + "\n")
	return out, w.lines, true
}

// write appends one line (already numbered w.lines); errors are swallowed so
// recording problems never affect the wrapped command.
func (w *LogWriter) write(s string) {
	if w.closed {
		return
	}
	n := int64(len(s))
	if w.tail == nil && w.headSz < w.cap/2 {
		if _, err := w.head.WriteString(s); err == nil {
			w.headSz += n
		} else {
			w.setErr(err)
		}
		w.headEnd = w.lines
		return
	}
	if w.tail == nil || w.tailSz >= w.cap/4 {
		w.rollTail()
	}
	if w.tail == nil {
		return
	}
	if _, err := w.tail.WriteString(s); err == nil {
		w.tailSz += n
	} else {
		w.setErr(err)
	}
}

func (w *LogWriter) rollTail() {
	if w.tail != nil {
		w.tail.Close()
		w.tail = nil
	}
	if len(w.segs) >= 2 {
		os.Remove(filepath.Join(w.dir, w.segs[0].name))
		w.segs = w.segs[1:]
	}
	name := fmt.Sprintf("output.tail.%d.log", w.lines)
	f, err := os.OpenFile(filepath.Join(w.dir, name), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		w.setErr(err)
		return
	}
	w.tail, w.tailSz = f, 0
	w.segs = append(w.segs, tailSeg{first: w.lines, name: name})
	w.dropped = w.segs[0].first - w.headEnd - 1
}

// Close closes the log files. A pending redraw line is only committed by
// Feed("", 0) (EOF), which the caller must send before Close.
func (w *LogWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	err := w.head.Close()
	if w.tail != nil {
		if e := w.tail.Close(); err == nil {
			err = e
		}
	}
	return err
}

// Lines is the total number of committed lines.
func (w *LogWriter) Lines() int64 { w.mu.Lock(); defer w.mu.Unlock(); return w.lines }

// Dropped is the number of lines removed by the cap.
func (w *LogWriter) Dropped() int64 { w.mu.Lock(); defer w.mu.Unlock(); return w.dropped }

func (w *LogWriter) setErr(err error) {
	if w.err == nil {
		w.err = err
	}
}

// Err returns the first write or rotate error, if any (sticky).
func (w *LogWriter) Err() error { w.mu.Lock(); defer w.mu.Unlock(); return w.err }
