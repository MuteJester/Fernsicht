package cpu

import (
	"testing"
	"time"
)

// A command name may contain spaces and ')'.
func TestParseStat(t *testing.T) {
	line := "4242 (my (odd) name) S 7 4242 4242 0 -1 4194304 1 0 0 0 150 50 70 30 20 0 1 0 1 1 1"
	p, ok := parseStat(4242, line)
	if !ok || p.PPID != 7 || p.PGID != 4242 || p.CPU != 3*time.Second {
		t.Errorf("parseStat = %+v, %v", p, ok)
	}
	if _, ok := parseStat(1, "garbage"); ok {
		t.Error("parseStat accepted garbage")
	}
}
