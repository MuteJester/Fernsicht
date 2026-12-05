package card

import (
	"fmt"
	"unicode"
	"unicode/utf8"

	"github.com/MuteJester/fernsicht/cli/internal/cfg"
)

// Limits bound the text on a card, so reading one stays cheap.
type Limits struct {
	Goal, Expect, WhenDone, Note, NotesShown, MaxNotes int
}

// DefaultLimits are the limits without a [cards] config.
func DefaultLimits() Limits {
	return Limits{Goal: 200, Expect: 200, WhenDone: 200, Note: 300, NotesShown: 8, MaxNotes: 100}
}

// LimitsFrom applies [cards]; zero values keep the default.
func LimitsFrom(c cfg.CardsSection) Limits {
	l := DefaultLimits()
	set := func(dst *int, v int) {
		if v > 0 {
			*dst = v
		}
	}
	set(&l.Goal, c.Goal)
	set(&l.Expect, c.Expect)
	set(&l.WhenDone, c.WhenDone)
	set(&l.Note, c.Note)
	set(&l.NotesShown, c.NotesShown)
	set(&l.MaxNotes, c.MaxNotes)
	return l
}

// Validate refuses text that is too long or not a single plain line.
// The writer gets the limit and rewrites; nothing is cut silently.
func Validate(field, text string, max int) error {
	if !utf8.ValidString(text) {
		return fmt.Errorf("%s is not valid UTF-8", field)
	}
	for _, r := range text {
		// U+2028/U+2029 are line and paragraph separators.
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return fmt.Errorf("%s must be one line without control characters", field)
		}
	}
	if n := utf8.RuneCountInString(text); n > max {
		return fmt.Errorf("%s is %d characters, the limit is %d: say it shorter", field, n, max)
	}
	return nil
}
