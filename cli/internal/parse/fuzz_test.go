package parse

import (
	"math"
	"testing"
	"unicode/utf8"
)

// Any line a program prints must leave the parsers without a panic,
// and a tick they report must be a usable fraction.
func FuzzParseLine(f *testing.F) {
	for _, s := range []string{
		"__fernsicht__ progress 3/10", `__fernsicht__ {"event":"progress","n":3,"total":10}`,
		"__fernsicht__ progress x", " 45%|████▌     | 45/100 [00:01<00:02, 3.1it/s]",
		"[3/12] Compiling foo", "Epoch 2/10", "\x1b[2K\r 10%", "100/0", "-5/10", "9999999999999999999/1",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, line string) {
		if mp, ok, err := MagicParse(line); ok && err == nil && mp.Event == MagicProgress {
			checkTick(t, line, mp.Tick)
		}
		if tk, _, ok := NewRegistry().MatchFirst(line); ok {
			checkTick(t, line, tk)
		}
	})
}

func checkTick(t *testing.T, line string, tk Tick) {
	t.Helper()
	if math.IsNaN(tk.Value) || math.IsInf(tk.Value, 0) || tk.Value < 0 || tk.Value > 1 {
		t.Errorf("%q: value %v outside [0,1]", line, tk.Value)
	}
	if !utf8.ValidString(tk.Label) && utf8.ValidString(line) {
		t.Errorf("%q: label %q is not valid UTF-8", line, tk.Label)
	}
}
