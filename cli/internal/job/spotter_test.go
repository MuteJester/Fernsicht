package job

import (
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSpotterMatchesBuiltins(t *testing.T) {
	positives := []string{
		"Traceback (most recent call last):",
		"ValueError: bad",
		"torch.cuda.OutOfMemoryError: CUDA out of memory",
		"Error in rule align_sample:",
		"Error in f(x) : object 'y' not found",
		"ERROR: failed",
		"[error] x",
		"panic: boom",
		"Killed",
		"Segmentation fault (core dumped)",
	}
	negatives := []string{
		"0 errors found",
		"error_rate=0.01",
		"Using ErrorHandler",
		"skilled worker",
	}
	for _, line := range positives {
		s := NewErrorSpotter(nil)
		if !s.Check(1, line) {
			t.Errorf("expected match for %q", line)
		}
	}
	for _, line := range negatives {
		s := NewErrorSpotter(nil)
		if s.Check(1, line) {
			t.Errorf("unexpected match for %q", line)
		}
	}
}

func TestSpotterKeepsFirst3Last5(t *testing.T) {
	s := NewErrorSpotter(nil)
	for i := int64(1); i <= 20; i++ {
		if !s.Check(i, "ValueError: line") {
			t.Fatalf("line %d should match", i)
		}
	}
	got := s.Errors()
	want := []int64{1, 2, 3, 16, 17, 18, 19, 20}
	if len(got) != len(want) {
		t.Fatalf("got %d errors, want %d: %+v", len(got), len(want), got)
	}
	for i, e := range got {
		if e.Line != want[i] {
			t.Errorf("errors[%d].Line = %d, want %d", i, e.Line, want[i])
		}
	}
}

func TestSpotterExtraPattern(t *testing.T) {
	extra := []*regexp.Regexp{regexp.MustCompile(`NaN loss`)}
	s := NewErrorSpotter(extra)
	if !s.Check(9, "step 9: NaN loss") {
		t.Fatal("extra pattern should match 'step 9: NaN loss'")
	}
	if s2 := NewErrorSpotter(nil); s2.Check(9, "step 9: NaN loss") {
		t.Fatal("without extra pattern the line should not match")
	}
}

func TestSpotterTruncates(t *testing.T) {
	s := NewErrorSpotter(nil)
	line := "ValueError: " + strings.Repeat("x", 1000)
	s.Check(1, line)
	got := s.Errors()
	if len(got) != 1 {
		t.Fatalf("got %d errors, want 1", len(got))
	}
	if n := utf8.RuneCountInString(got[0].Text); n != 300 {
		t.Errorf("Text rune length = %d, want 300", n)
	}
}

func TestSpotterTruncatesOnRuneBoundary(t *testing.T) {
	s := NewErrorSpotter(nil)
	// Multi-byte runes: a byte-based cut at 300 would split one.
	line := "ValueError: " + strings.Repeat("é", 1000)
	s.Check(1, line)
	got := s.Errors()
	if len(got) != 1 {
		t.Fatalf("got %d errors, want 1", len(got))
	}
	if !utf8.ValidString(got[0].Text) {
		t.Fatalf("truncated text is not valid UTF-8")
	}
	if n := utf8.RuneCountInString(got[0].Text); n != 300 {
		t.Errorf("Text rune length = %d, want 300", n)
	}
}

func TestSpotterNoMatchesGivesNil(t *testing.T) {
	s := NewErrorSpotter(nil)
	s.Check(1, "all good")
	if got := s.Errors(); len(got) != 0 {
		t.Fatalf("got %+v, want none", got)
	}
}

func TestSpotterNoDuplicatesWhenFewMatches(t *testing.T) {
	s := NewErrorSpotter(nil)
	for i := int64(1); i <= 5; i++ {
		s.Check(i, "ValueError: line")
	}
	got := s.Errors()
	if len(got) != 5 {
		t.Fatalf("got %d errors, want 5: %+v", len(got), got)
	}
	for i, e := range got {
		if e.Line != int64(i+1) {
			t.Errorf("errors[%d].Line = %d, want %d", i, e.Line, i+1)
		}
	}
}
