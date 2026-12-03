package job

import (
	"regexp"
	"strings"
)

// spotterMaxText is the longest text kept per error line, in runes.
const spotterMaxText = 300

const (
	spotterHeadKeep = 3 // first matches kept
	spotterTailKeep = 5 // most recent matches kept
)

// builtinErrorPatterns flag lines that usually carry the real failure:
// Python tracebacks and exceptions, Snakemake rule errors, generic
// error/fatal prefixes, Go panics, OOM kills and segfaults.
var builtinErrorPatterns = []*regexp.Regexp{
	regexp.MustCompile(`^Traceback \(most recent call last\):`),
	regexp.MustCompile(`^([A-Za-z_][\w.]*)?(Error|Exception)(:|\s|$)`),
	regexp.MustCompile(`Error in rule \S+`),
	regexp.MustCompile(`^Error( in |:)`),
	regexp.MustCompile(`(?i)^\s*\[?(error|fatal)\]?[:\s]`),
	regexp.MustCompile(`^panic: `),
	regexp.MustCompile(`(^|\s)Killed(\s|$)`),
	regexp.MustCompile(`(?i)out of memory`),
	regexp.MustCompile(`(?i)segmentation fault|core dumped`),
}

// ErrorSpotter records the lines of an output stream that look like
// errors. It keeps the first few and the most recent few matches so a
// digest can show how a run started failing and how it ended. It is not
// safe for concurrent use.
type ErrorSpotter struct {
	patterns []*regexp.Regexp
	head     []ErrorLine
	tail     []ErrorLine
}

// NewErrorSpotter returns a spotter that uses the built-in patterns plus
// any extra ones supplied.
func NewErrorSpotter(extra []*regexp.Regexp) *ErrorSpotter {
	patterns := make([]*regexp.Regexp, 0, len(builtinErrorPatterns)+len(extra))
	patterns = append(patterns, builtinErrorPatterns...)
	patterns = append(patterns, extra...)
	return &ErrorSpotter{patterns: patterns}
}

// Check reports whether text matches any pattern. On a match the line is
// recorded under lineNo, with its text truncated to 300 runes.
func (s *ErrorSpotter) Check(lineNo int64, text string) bool {
	matched := false
	for _, re := range s.patterns {
		if re.MatchString(text) {
			matched = true
			break
		}
	}
	if !matched {
		return false
	}
	e := ErrorLine{Line: lineNo, Text: truncateRunes(strings.ToValidUTF8(text, "�"), spotterMaxText)}
	if len(s.head) < spotterHeadKeep {
		s.head = append(s.head, e)
		return true
	}
	if len(s.tail) == spotterTailKeep {
		copy(s.tail, s.tail[1:])
		s.tail[spotterTailKeep-1] = e
	} else {
		s.tail = append(s.tail, e)
	}
	return true
}

// Errors returns the first 3 and last 5 recorded matches in line order.
// A line that is in both groups appears once.
func (s *ErrorSpotter) Errors() []ErrorLine {
	out := make([]ErrorLine, 0, len(s.head)+len(s.tail))
	out = append(out, s.head...)
	for _, e := range s.tail {
		if len(out) > 0 && e.Line <= out[len(out)-1].Line {
			continue
		}
		out = append(out, e)
	}
	return out
}

// truncateRunes returns at most max runes of s, cutting only on rune
// boundaries.
func truncateRunes(s string, max int) string {
	n := 0
	for i := range s {
		if n == max {
			return s[:i]
		}
		n++
	}
	return s
}
