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
