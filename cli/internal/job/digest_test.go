package job

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestFormatDuration(t *testing.T) {
	cases := map[time.Duration]string{
		4 * time.Second:                 "4s",
		59 * time.Second:                "59s",
		38 * time.Minute:                "38m",
		72 * time.Minute:                "1h12m",
		51 * time.Hour:                  "2d3h",
		-5 * time.Second:                "0s",
		90 * time.Second:                "1m30s",
		85 * time.Second:                "1m25s",
		120 * time.Second:               "2m",
		9*time.Minute + 59*time.Second:  "9m59s",
		10*time.Minute + 30*time.Second: "10m",
	}
	for d, want := range cases {
		if got := FormatDuration(d); got != want {
			t.Errorf("FormatDuration(%v)=%q want %q", d, got, want)
		}
	}
}

func TestFormatCount(t *testing.T) {
	cases := map[int]string{6301: "6,301", 999: "999", 1234567: "1,234,567", 0: "0", -1500: "-1,500"}
	for n, want := range cases {
		if got := FormatCount(n); got != want {
			t.Errorf("FormatCount(%d)=%q want %q", n, got, want)
		}
	}
}

func fp(v float64) *float64 { return &v }

func digestBase(now time.Time) Record {
	return Record{
		ID: 7, Name: "train", Host: "h", State: StateRunning,
		StartedAt: now.Add(-72 * time.Minute), ElapsedSec: 72 * 60,
		HeartbeatAt: now, LogPath: "/x/output.log", LogLines: 42,
	}
}

func TestDigestStates(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	prog := func(upd time.Duration) *Progress {
		return &Progress{Fraction: 0.63, N: 6301, Total: 10000, Unit: "samples",
			RatePerSec: fp(12.4), EtaSec: fp(38 * 60), UpdatedAt: now.Add(-upd)}
	}
	end := now
	tests := []struct {
		name string
		mod  func(*Record)
		want string
	}{
		{"running progress", func(r *Record) { r.Progress = prog(4 * time.Second) },
			"job 7 \"train\" · running · 63% (6,301/10,000 samples) · 12.4 samples/s · ETA 38m\nelapsed 1h12m · last progress 4s ago"},
		{"running no progress", func(r *Record) {
			lo := now.Add(-3 * time.Second)
			r.LastOutputAt = &lo
		}, "job 7 \"train\" · running · no progress reported\nelapsed 1h12m · last output 3s ago"},
		{"stalled", func(r *Record) { r.Stalled = true; r.Progress = prog(21 * time.Minute) },
			"job 7 \"train\" · STALLED · 63% (6,301/10,000 samples) · no progress for 21m\nelapsed 1h12m · last progress 21m ago"},
		{"stalled no progress", func(r *Record) {
			r.Stalled = true
			lo := now.Add(-21 * time.Minute)
			r.LastOutputAt = &lo
		}, "job 7 \"train\" · STALLED · no output for 21m\nelapsed 1h12m · last output 21m ago"},
		{"succeeded", func(r *Record) {
			r.State = StateSucceeded
			r.EndedAt = &end
			r.ElapsedSec = 110 * 60
			p := prog(0)
			p.Fraction, p.N = 1, 10000
			r.Progress = p
			r.Exit = &Exit{}
		}, "job 7 \"train\" · succeeded · 100% (10,000/10,000 samples) · took 1h50m\nlog: /x/output.log (42 lines)"},
		{"failed", func(r *Record) {
			r.State = StateFailed
			r.EndedAt = &end
			r.Progress = prog(0)
			r.Exit = &Exit{Code: 1}
			r.Errors = []ErrorLine{{Line: 40, Text: "Traceback (most recent call last):"}}
			r.Tail = []string{"a", "b"}
		}, "job 7 \"train\" · FAILED (exit 1) after 1h12m at 63%\nerrors:\n  40: Traceback (most recent call last):\nlast lines:\n  a\n  b\nlog: /x/output.log (42 lines)"},
		{"canceled", func(r *Record) {
			r.State = StateCanceled
			r.EndedAt = &end
			r.ElapsedSec = 12 * 60
			p := prog(0)
			p.Fraction = 0.4
			r.Progress = p
		}, "job 7 \"train\" · canceled after 12m at 40%\nlog: /x/output.log (42 lines)"},
		{"lost", func(r *Record) {
			r.State = StateLost
			r.HeartbeatAt = now.Add(-5 * time.Minute)
			r.Progress = prog(10 * time.Minute)
		}, "job 7 \"train\" · LOST (supervisor gone, last heartbeat 5m ago) at 63%\nlog: /x/output.log (42 lines)"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := digestBase(now)
			tc.mod(&r)
			if got := Digest(r, "h", now); got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

func TestDigestTruncatesAndRemoteHost(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	r := digestBase(now)
	r.Host = "gpu-node-3"
	if got := Digest(r, "h", now); !strings.Contains(got, "· host gpu-node-3") {
		t.Errorf("missing host: %q", got)
	}
	r = digestBase(now)
	r.State = StateFailed
	r.Exit = &Exit{Code: 1}
	r.Tail = []string{strings.Repeat("é", 1000), "bad\xff\x00utf"}
	for _, l := range strings.Split(Digest(r, "h", now), "\n") {
		if n := utf8.RuneCountInString(l); n > 300 {
			t.Errorf("line has %d runes", n)
		}
		if !utf8.ValidString(l) || strings.ContainsRune(l, 0) {
			t.Errorf("invalid line %q", l)
		}
	}
}

// A running job never shows 100%: 0.996 would round up, so the display
// is capped at 99% until the job is terminal.
func TestDigestRunningCapsAt99(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	r := digestBase(now)
	r.Progress = &Progress{Fraction: 0.996, N: 996, Total: 1000, UpdatedAt: now}
	if got := Digest(r, "h", now); !strings.Contains(got, "running · 99% (996/1,000)") {
		t.Errorf("running at 0.996:\n%s", got)
	}
	r.State = StateSucceeded
	r.Progress.Fraction, r.Progress.N = 1, 1000
	if got := Digest(r, "h", now); !strings.Contains(got, "succeeded · 100%") {
		t.Errorf("succeeded:\n%s", got)
	}
	for _, c := range []struct {
		f    float64
		st   State
		want int
	}{{0.996, StateRunning, 99}, {1, StateRunning, 100}, {0.5, StateRunning, 50}, {0.996, StateFailed, 100}, {1, StateSucceeded, 100}} {
		if got := DisplayPercent(c.f, c.st); got != c.want {
			t.Errorf("DisplayPercent(%v, %v)=%d want %d", c.f, c.st, got, c.want)
		}
	}
}

// Stalled at 100% means the output went quiet, not the progress.
func TestDigestStalledAtCompleteSaysNoOutput(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	r := digestBase(now)
	r.Progress = &Progress{Fraction: 1, N: 10, Total: 10, UpdatedAt: now.Add(-time.Hour)}
	lo := now.Add(-11 * time.Minute)
	r.LastOutputAt = &lo
	r.Stalled = true
	if got := Digest(r, "h", now); !strings.Contains(got, "no output for 11m") {
		t.Errorf("stalled at 100%%:\n%s", got)
	}
}

func TestDigestCountOnlyProgress(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	r := Record{ID: 7, Name: "load", State: StateRunning, StartedAt: now.Add(-time.Minute),
		Progress: &Progress{N: 1234, Unit: "row", UpdatedAt: now.Add(-2 * time.Second)}}
	got := Digest(r, "", now)
	if !strings.Contains(got, "running · 1,234 row") || strings.Contains(got, "0%") {
		t.Errorf("digest = %q", got)
	}
}

func TestProgressText(t *testing.T) {
	if got := ProgressText(&Progress{N: 1234, Unit: "row"}, StateRunning); got != "1,234 row" {
		t.Errorf("count-only = %q", got)
	}
	if got := ProgressText(&Progress{N: 63, Total: 100, Fraction: 0.63}, StateRunning); got != "63%" {
		t.Errorf("with total = %q", got)
	}
}

func TestFormatTimeout(t *testing.T) {
	cases := map[time.Duration]string{
		100 * time.Second:       "1m40s",
		9 * time.Minute:         "9m",
		2 * time.Hour:           "2h",
		90 * time.Minute:        "1h30m",
		45 * time.Second:        "45s",
		1500 * time.Millisecond: "2s",
	}
	for d, want := range cases {
		if got := FormatTimeout(d); got != want {
			t.Errorf("FormatTimeout(%v) = %q, want %q", d, got, want)
		}
	}
}

func TestCleanLineCollapsesBars(t *testing.T) {
	in := "train:  58%|████████▋      | 29/50 [02:24<01:44,  4.97s/epoch]"
	want := "train:  58%|…| 29/50 [02:24<01:44,  4.97s/epoch]"
	if got := cleanLine(in); got != want {
		t.Errorf("cleanLine(bar) = %q, want %q", got, want)
	}
	if got := cleanLine("a ██ b"); got != "a ██ b" {
		t.Errorf("short run changed: %q", got)
	}
}

func TestDigestBudget(t *testing.T) {
	now := time.Unix(1e9, 0)
	rec := digestBase(now)
	rec.State = StateFailed
	end := now
	rec.EndedAt = &end
	rec.Exit = &Exit{Code: 1}
	rec.Error = strings.Repeat("e", 1000)
	long := strings.Repeat("█x text ", 125)
	for i := 0; i < spotterHeadKeep+spotterTailKeep; i++ {
		rec.Errors = append(rec.Errors, ErrorLine{Line: int64(i + 1), Text: long})
	}
	for i := 0; i < tailLines; i++ {
		rec.Tail = append(rec.Tail, long)
	}
	lines := strings.Split(Digest(rec, "h", now), "\n")
	if len(lines) > 23 {
		t.Errorf("digest has %d lines, budget 23", len(lines))
	}
	for i, l := range lines {
		if n := len([]rune(l)); n > digestLineMax {
			t.Errorf("line %d has %d runes, budget %d", i, n, digestLineMax)
		}
	}
}

// A quiet job that still computes says so instead of STALLED.
func TestDigestQuietButBusy(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	r := digestBase(now)
	lo := now.Add(-25 * time.Minute)
	r.LastOutputAt = &lo
	r.Busy = true
	got := Digest(r, "h", now)
	first := strings.SplitN(got, "\n", 2)[0]
	if !strings.Contains(first, "running") || !strings.Contains(first, "quiet for 25m, CPU busy") || strings.Contains(got, "STALLED") {
		t.Errorf("busy digest:\n%s", got)
	}
}

// Busy and silent for long: a warning to look, not a stall.
func TestDigestBusySilent(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	r := digestBase(now)
	lo := now.Add(-75 * time.Minute)
	r.LastOutputAt = &lo
	r.Busy, r.BusySilent = true, true
	got := Digest(r, "h", now)
	first := strings.SplitN(got, "\n", 2)[0]
	want := fmt.Sprintf("BUSY, SILENT · no output for 1h15m, CPU busy: check fernsicht logs %d", r.ID)
	if !strings.Contains(first, want) || strings.Contains(got, "STALLED") {
		t.Errorf("digest:\n%s\nwant first line to hold %q", got, want)
	}
}
