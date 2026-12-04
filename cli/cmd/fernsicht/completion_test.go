package main

import (
	"flag"
	"strings"
	"testing"
)

// The completion list of run flags is the flag set, no more, no less.
func TestCompletionRunFlagsMatchFlagSet(t *testing.T) {
	var f runFlags
	fs := newRunFlagSet("run", &f)
	defined := map[string]bool{}
	fs.VisitAll(func(fl *flag.Flag) { defined[fl.Name] = true })
	listed := map[string]bool{}
	for _, c := range runCompletionFlags {
		name := strings.TrimLeft(c, "-")
		listed[name] = true
		if !defined[name] {
			t.Errorf("completion lists %s, which run does not define", c)
		}
	}
	for name := range defined {
		if !listed[name] {
			t.Errorf("run defines --%s, which completion does not list", name)
		}
	}
}

// doctor colours only a Unix terminal without NO_COLOR: an old Windows
// console would print the escape codes.
func TestDoctorColor(t *testing.T) {
	cases := []struct {
		goos, noColor string
		term, want    bool
	}{
		{"linux", "", true, true},
		{"darwin", "", true, true},
		{"linux", "1", true, false},
		{"linux", "", false, false},
		{"windows", "", true, false},
	}
	for _, c := range cases {
		if got := doctorColor(c.goos, c.noColor, c.term); got != c.want {
			t.Errorf("doctorColor(%q, %q, %v) = %v, want %v", c.goos, c.noColor, c.term, got, c.want)
		}
	}
}
