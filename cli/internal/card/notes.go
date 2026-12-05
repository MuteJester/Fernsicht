package card

import (
	"fmt"
	"path/filepath"
	"time"
)

// Note is one signed note on a job.
type Note struct {
	At   time.Time `json:"at"`
	By   Who       `json:"by"`
	Text string    `json:"text"`
}

// AddNote appends n after checking it against l. The note cap is
// checked before appending, so N writers racing at the cap may pass it
// by up to N-1: a token budget, not a hard limit.
func AddNote(dir string, n Note, l Limits) error {
	if err := Validate("note", n.Text, l.Note); err != nil {
		return err
	}
	have, err := Notes(dir)
	if err != nil {
		return err
	}
	if len(have) >= l.MaxNotes {
		return fmt.Errorf("job has %d notes, the limit (max_notes in [cards]) is %d", len(have), l.MaxNotes)
	}
	if n.At.IsZero() {
		n.At = time.Now()
	}
	return appendLine(filepath.Join(dir, notesFile), n)
}

// Notes returns every note, oldest first.
func Notes(dir string) ([]Note, error) { return readLines[Note](filepath.Join(dir, notesFile)) }
