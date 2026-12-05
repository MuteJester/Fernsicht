// Package card keeps a job's card: who started it and why, what is
// expected, notes others left, and who follows it. Everything is plain
// files in the job's folder.
package card

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

const (
	cardFile      = "card.json"
	notesFile     = "notes.jsonl"
	followersFile = "followers.jsonl"
	deliveredFile = "delivered.jsonl"
	maxLine       = 4000 // appended lines stay below 4 KB: concurrent appends do not interleave
)

// Intent is what the starter says about the job.
type Intent struct {
	Goal     string `json:"goal,omitempty"`
	Expect   string `json:"expect,omitempty"`
	WhenDone string `json:"when_done,omitempty"`
}

// Card is the job's card.json.
type Card struct {
	Intent
	StartedBy Who       `json:"started_by"`
	StartedAt time.Time `json:"started_at"`
	GitBranch string    `json:"git_branch,omitempty"`
	GitCommit string    `json:"git_commit,omitempty"`
	GitDirty  bool      `json:"git_dirty,omitempty"`
	Alerts    string    `json:"alerts,omitempty"` // summary of the job's alerts and wake
}

// Write replaces dir's card atomically.
func Write(dir string, c Card) error {
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, cardFile)
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return fmt.Errorf("card: write: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("card: rename: %w", err)
	}
	return nil
}

// Read loads dir's card; a job without one has the zero Card.
func Read(dir string) (Card, error) {
	var c Card
	data, err := os.ReadFile(filepath.Join(dir, cardFile))
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(data, &c)
}

// appendLine appends v as one JSON line with a single write.
func appendLine(path string, v any) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // <, > and & stay one byte each
	if err := enc.Encode(v); err != nil {
		return err
	}
	b := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	if len(b) >= maxLine {
		return fmt.Errorf("card: entry of %d bytes is over the %d-byte limit: say it shorter", len(b), maxLine)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	_, werr := f.Write(append(b, '\n'))
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	return werr
}

// readLines decodes each JSON line of path into a new T, skipping lines
// that do not parse (a torn write must not hide the rest).
func readLines[T any](path string) ([]T, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []T
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 8192), 64*1024)
	for sc.Scan() {
		var v T
		if json.Unmarshal(sc.Bytes(), &v) == nil {
			out = append(out, v)
		}
	}
	return out, sc.Err()
}
