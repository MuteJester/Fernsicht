package job

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"
)

// Event is one line of events.jsonl.
type Event struct {
	T        time.Time `json:"t"`
	Type     string    `json:"type"`
	Fraction *float64  `json:"fraction,omitempty"`
	N        int       `json:"n,omitempty"`
	Total    int       `json:"total,omitempty"`
	Line     int64     `json:"line,omitempty"`
	Text     string    `json:"text,omitempty"`
	Label    string    `json:"label,omitempty"`
	State    string    `json:"state,omitempty"`
	ExitCode *int      `json:"exit_code,omitempty"`
}

const eventsFile = "events.jsonl"

// FollowEvents reads path from the beginning, then polls for appended
// lines, calling fn for each event until fn returns true (returns nil) or
// ctx ends (returns ctx.Err()). A missing file is waited for.
func FollowEvents(ctx context.Context, path string, poll time.Duration, fn func(Event) (stop bool)) error {
	if poll <= 0 {
		poll = 200 * time.Millisecond
	}
	var f *os.File
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	var rd *bufio.Reader
	var partial []byte
	for {
		if f == nil {
			if nf, err := os.Open(path); err == nil {
				f, rd = nf, bufio.NewReader(nf)
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		for rd != nil {
			chunk, err := rd.ReadBytes('\n')
			partial = append(partial, chunk...)
			if err != nil {
				if err != io.EOF {
					return err
				}
				break
			}
			line := partial
			partial = nil
			var ev Event
			if json.Unmarshal(line, &ev) != nil {
				continue
			}
			if fn(ev) {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
}
