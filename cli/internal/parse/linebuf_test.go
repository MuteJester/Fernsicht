package parse

import (
	"strings"
	"testing"
)

func collect(lb *LineBuffer) (lines []string) {
	lb.Emit = func(stripped, _ []byte) {
		lines = append(lines, string(stripped))
	}
	return
}

func TestLineBuffer_NewlineBoundary(t *testing.T) {
	var lb LineBuffer
	lines := collect(&lb)
	lb.Emit = func(stripped, _ []byte) {
		lines = append(lines, string(stripped))
	}
	_, _ = lb.Write([]byte("a\nb\nc\n"))
	if len(lines) != 3 || lines[0] != "a" || lines[1] != "b" || lines[2] != "c" {
		t.Errorf("got %v", lines)
	}
}

func TestLineBuffer_CarriageReturnBoundary(t *testing.T) {
	// tqdm-style: \r-only progress redraws.
	var lb LineBuffer
	var lines []string
	lb.Emit = func(stripped, _ []byte) {
		lines = append(lines, string(stripped))
	}
	_, _ = lb.Write([]byte("\rTraining: 10%\rTraining: 20%\rTraining: 30%\n"))
	// First "" before initial \r, then three frames, then trailing "".
	want := []string{"", "Training: 10%", "Training: 20%", "Training: 30%"}
	if len(lines) < 4 {
		t.Fatalf("expected at least 4 emissions; got %v", lines)
	}
	for i, w := range want {
		if lines[i] != w {
			t.Errorf("emission %d: got %q, want %q", i, lines[i], w)
		}
	}
}

func TestLineBuffer_StripsAnsi(t *testing.T) {
	var lb LineBuffer
	var lines []string
	lb.Emit = func(stripped, _ []byte) {
		lines = append(lines, string(stripped))
	}
	_, _ = lb.Write([]byte("\x1b[31mhello\x1b[0m world\n"))
	if len(lines) != 1 || lines[0] != "hello world" {
		t.Errorf("got %v", lines)
	}
}

func TestLineBuffer_AltScreenEvent(t *testing.T) {
	var lb LineBuffer
	var sawEnter bool
	lb.EventSink = func(ev AnsiEvent) {
		if ev == EventAltScreenEnter {
			sawEnter = true
		}
	}
	lb.Emit = func(stripped, _ []byte) {}
	// Alt-screen escape inside a line.
	_, _ = lb.Write([]byte("before\x1b[?1049hafter\n"))
	if !sawEnter {
		t.Errorf("expected EventAltScreenEnter to be sunk")
	}
}

func TestLineBuffer_LineLengthCap(t *testing.T) {
	var lb LineBuffer
	lb.MaxLen = 16
	var lines []string
	lb.Emit = func(stripped, _ []byte) {
		lines = append(lines, string(stripped))
	}
	long := strings.Repeat("x", 100)
	_, _ = lb.Write([]byte(long + "\n"))
	// Should emit a truncated line at the cap, then the boundary
	// flushes nothing (overflow already emitted).
	if len(lines) == 0 {
		t.Fatal("expected at least one emission")
	}
	if len(lines[0]) > lb.MaxLen {
		t.Errorf("expected emission length <= MaxLen=%d; got %d", lb.MaxLen, len(lines[0]))
	}
}

func TestLineBuffer_HandlesPartialLineAtFlush(t *testing.T) {
	var lb LineBuffer
	var lines []string
	lb.Emit = func(stripped, _ []byte) {
		lines = append(lines, string(stripped))
	}
	_, _ = lb.Write([]byte("partial without newline"))
	if len(lines) != 0 {
		t.Errorf("should not emit before boundary or Flush; got %v", lines)
	}
	lb.Flush()
	if len(lines) != 1 || lines[0] != "partial without newline" {
		t.Errorf("Flush should emit pending; got %v", lines)
	}
}

func TestLineBufferBoundary(t *testing.T) {
	type got struct {
		s string
		b byte
	}
	var out []got
	lb := &LineBuffer{}
	lb.Emit = func(s, _ []byte) { out = append(out, got{string(s), lb.Boundary()}) }
	lb.Write([]byte("a\rb\nc"))
	lb.Flush()
	want := []got{{"a", '\r'}, {"b", '\n'}, {"c", 0}}
	if len(out) != 3 || out[0] != want[0] || out[1] != want[1] || out[2] != want[2] {
		t.Fatalf("got %v want %v", out, want)
	}
}

// Backspace moves back over what it erases, as a terminal shows it:
// macOS echoes the ^D a pty gets at end of input as "^D\b\b".
func TestLineBuffer_AppliesBackspace(t *testing.T) {
	var lines []string
	lb := LineBuffer{Emit: func(stripped, _ []byte) { lines = append(lines, string(stripped)) }}
	_, _ = lb.Write([]byte("^D\b\b50 200\nabc\bX\n\b\bok\nné\bz\n"))
	want := []string{"50 200", "abX", "ok", "nz"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, want %q", lines, want)
	}
}
