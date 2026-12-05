package card

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// Whatever Validate accepts is one line of valid text within the limit,
// so it cannot forge a line on a card or a follower message.
func FuzzValidate(f *testing.F) {
	for _, s := range []string{"train on split B", "a\nb", "a b", "M\xfcller", "\x1b[31mred", strings.Repeat("é", 120)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if err := Validate("goal", s, 200); err != nil {
			return
		}
		if !utf8.ValidString(s) || strings.ContainsAny(s, "\n\r\x1b  ") || utf8.RuneCountInString(s) > 200 {
			t.Errorf("Validate accepted %q", s)
		}
	})
}
