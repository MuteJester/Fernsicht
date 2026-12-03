package job

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Exit codes of `fernsicht wait` (docs/job-format.md).
const (
	ExitSucceeded      = 0
	ExitFailed         = 1
	ExitCanceledOrLost = 2
	ExitStalled        = 3
	ExitTimeout        = 4
	ExitMatched        = 5
	ExitUsage          = 64
)

// PollInterval is how often Wait re-reads the jobs.
var PollInterval = 500 * time.Millisecond

// UntilKind selects the condition Wait blocks on.
type UntilKind int

const (
	UntilAttention UntilKind = iota // terminal or stalled (default)
	UntilDone                       // terminal only
	UntilStalled                    // stalled or terminal
	UntilProgress                   // fraction reached, or terminal
	UntilMatch                      // new log line matches, or terminal
)

// Until is a parsed --until condition.
type Until struct {
	Kind     UntilKind
	Fraction float64
	Match    *regexp.Regexp
}

// ParseUntil parses "", "done", "stalled", "progress:F" and "match:RE".
func ParseUntil(s string) (Until, error) {
	switch {
	case s == "":
		return Until{Kind: UntilAttention}, nil
	case s == "done":
		return Until{Kind: UntilDone}, nil
	case s == "stalled":
		return Until{Kind: UntilStalled}, nil
	case strings.HasPrefix(s, "progress:"):
		f, err := strconv.ParseFloat(strings.TrimPrefix(s, "progress:"), 64)
		if err != nil || !(f > 0 && f <= 1) {
			return Until{}, fmt.Errorf("bad --until %q: progress wants a fraction in (0, 1]", s)
		}
		return Until{Kind: UntilProgress, Fraction: f}, nil
	case strings.HasPrefix(s, "match:"):
		pat := strings.TrimPrefix(s, "match:")
		if pat == "" {
			return Until{}, fmt.Errorf("bad --until %q: empty pattern", s)
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return Until{}, fmt.Errorf("bad --until %q: %v", s, err)
		}
		return Until{Kind: UntilMatch, Match: re}, nil
	}
	return Until{}, fmt.Errorf("bad --until %q (want done, stalled, progress:F or match:REGEX)", s)
}

// CodeFor maps a terminal record to its wait exit code.
func CodeFor(rec Record) int {
	switch rec.State {
	case StateSucceeded:
		return ExitSucceeded
	case StateFailed:
		return ExitFailed
	}
	return ExitCanceledOrLost
}

// WaitResult is the outcome of Wait. Records are the assessed jobs that
// triggered the return, or all jobs on timeout.
type WaitResult struct {
	Code    int
	Records []Record
}

// allPrecedence ranks codes for --all: 1 > 2 > 3 > 5 > 0.
func allPrecedence(code int) int {
	switch code {
	case ExitFailed:
		return 5
	case ExitCanceledOrLost:
		return 4
	case ExitStalled:
		return 3
	case ExitMatched:
		return 2
	}
	return 1
}

// Wait blocks until the condition is met for any (or all) of ids, the
// timeout elapses (ExitTimeout) or ctx is done. A non-existent id is an
// error wrapping ErrNotFound. Terminal jobs it returns on are marked seen.
func Wait(ctx context.Context, s *Store, ids []int, u Until, all bool, timeout time.Duration, p Probe) (WaitResult, error) {
	jobs := make([]*waitJob, len(ids))
	for i, id := range ids {
		rec, err := s.Read(id)
		if err != nil {
			return WaitResult{}, fmt.Errorf("job %d: %w", id, err)
		}
		jobs[i] = &waitJob{id: id, cursor: logBaseline(s, rec), rec: *rec}
	}
	deadline := time.Now().Add(timeout)
	first := true

	for {
		now := time.Now()
		for _, j := range jobs {
			if !first {
				if rec, err := s.Read(j.id); err == nil {
					j.rec = *rec
				}
			}
			j.rec = s.WithMarkers(Assess(j.rec, now, p))
			if j.met {
				continue
			}
			j.met, j.code = evaluate(s, j, u)
		}
		first = false

		var hit []Record
		if all {
			done := true
			code, rank := ExitSucceeded, 0
			for _, j := range jobs {
				if !j.met {
					done = false
					break
				}
				if r := allPrecedence(j.code); r > rank {
					rank, code = r, j.code
				}
			}
			if done {
				for _, j := range jobs {
					hit = append(hit, j.rec)
				}
				return finishWait(s, code, hit), nil
			}
		} else {
			for _, j := range jobs {
				if j.met {
					return finishWait(s, j.code, []Record{j.rec}), nil
				}
			}
		}

		remaining := time.Until(deadline)
		if remaining <= 0 {
			for _, j := range jobs {
				hit = append(hit, j.rec)
			}
			return finishWait(s, ExitTimeout, hit), nil
		}
		d := PollInterval
		if remaining < d {
			d = remaining
		}
		t := time.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return WaitResult{}, ctx.Err()
		case <-t.C:
		}
	}
}

// waitJob is Wait's per-job state.
type waitJob struct {
	id     int
	cursor int64 // last log line already scanned
	met    bool
	code   int
	rec    Record
}

// finishWait marks terminal jobs seen and builds the result.
func finishWait(s *Store, code int, recs []Record) WaitResult {
	for _, r := range recs {
		if r.State.Terminal() {
			_ = s.MarkSeen(r.ID)
		}
	}
	return WaitResult{Code: code, Records: recs}
}

// evaluate reports whether j meets u, and the code to return.
func evaluate(s *Store, j *waitJob, u Until) (bool, int) {
	rec := j.rec
	if rec.State.Terminal() {
		return true, CodeFor(rec)
	}
	switch u.Kind {
	case UntilAttention, UntilStalled:
		if rec.Stalled {
			return true, ExitStalled
		}
	case UntilProgress:
		if rec.Progress != nil && rec.Progress.Fraction >= u.Fraction {
			return true, ExitMatched
		}
	case UntilMatch:
		lines, err := ReadLogFrom(s.JobDir(rec.ID), j.cursor)
		if err != nil {
			return false, 0
		}
		for _, l := range lines {
			if l.No > j.cursor {
				j.cursor = l.No
			}
			if u.Match.MatchString(l.Text) {
				return true, ExitMatched
			}
		}
	}
	return false, 0
}

// logBaseline is the last committed log line number at call time, read
// from the log files (job.json's LogLines can lag by up to a second).
// It falls back to rec.LogLines if the log cannot be read.
func logBaseline(s *Store, rec *Record) int64 {
	lines, err := ReadLogFrom(s.JobDir(rec.ID), 0)
	if err != nil {
		return rec.LogLines
	}
	base := int64(0)
	for _, l := range lines {
		if l.No > base {
			base = l.No
		}
	}
	return base
}
