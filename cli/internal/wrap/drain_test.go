//go:build unix

package wrap

import (
	"context"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A HUP-immune background child that keeps the job's output open must
// not keep Run waiting once the main command has exited.
const holdOutput = `(trap "" HUP; sleep 20) & echo done`

func runBackgroundChild(t *testing.T, pty bool) {
	t.Helper()
	var mu sync.Mutex
	var lines []string
	start := time.Now()
	res, err := Run(context.Background(), Options{
		Command:  "sh",
		Args:     []string{"-c", holdOutput},
		Stdout:   io.Discard,
		Stderr:   io.Discard,
		Stdin:    strings.NewReader(""),
		ForcePty: pty,
		NoPty:    !pty,
		OnLine: func(text string, _ byte) {
			mu.Lock()
			lines = append(lines, text)
			mu.Unlock()
		},
	})
	took := time.Since(start)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d, want 0", res.ExitCode)
	}
	if took > 6*time.Second {
		t.Fatalf("Run took %v; the background child held it", took)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.Contains(strings.Join(lines, "\n"), "done") {
		t.Fatalf("lines = %q, want one with done", lines)
	}
}

func TestRunPtyBackgroundChildDoesNotHold(t *testing.T) { runBackgroundChild(t, true) }

func TestRunPipeBackgroundChildDoesNotHold(t *testing.T) { runBackgroundChild(t, false) }

func TestNoCallbacksAfterReturn(t *testing.T) {
	for _, pty := range []bool{true, false} {
		var n atomic.Int64
		_, err := Run(context.Background(), Options{
			Command:  "sh",
			Args:     []string{"-c", `(trap "" HUP; for i in $(seq 50); do echo late; sleep 0.1; done) & echo done`},
			Stdout:   io.Discard,
			Stderr:   io.Discard,
			Stdin:    strings.NewReader(""),
			ForcePty: pty,
			NoPty:    !pty,
			OnLine:   func(string, byte) { n.Add(1) },
		})
		if err != nil {
			t.Fatalf("pty=%v Run: %v", pty, err)
		}
		before := n.Load()
		time.Sleep(time.Second)
		if after := n.Load(); after != before {
			t.Fatalf("pty=%v: %d OnLine calls after Run returned", pty, after-before)
		}
	}
}

// slowWriter is a terminal that drains slowly (a slow SSH link).
type slowWriter struct{}

func (slowWriter) Write(p []byte) (int, error) {
	time.Sleep(time.Millisecond)
	return len(p), nil
}

// Output the command printed before exiting is never dropped because
// the terminal is slow to take it: the grace only ends once the output
// goes quiet.
func TestDrainSlowTerminalKeepsTail(t *testing.T) {
	for _, pty := range []bool{true, false} {
		var mu sync.Mutex
		var last string
		_, err := Run(context.Background(), Options{
			Command:  "sh",
			Args:     []string{"-c", `head -c 3000 /dev/zero | tr '\0' x; echo; echo FINAL-SUMMARY`},
			Stdout:   slowWriter{},
			Stderr:   io.Discard,
			Stdin:    strings.NewReader(""),
			ForcePty: pty,
			NoPty:    !pty,
			OnLine: func(text string, _ byte) {
				if text == "" { // the pty's CR-LF
					return
				}
				mu.Lock()
				last = text
				mu.Unlock()
			},
		})
		if err != nil {
			t.Fatalf("pty=%v Run: %v", pty, err)
		}
		mu.Lock()
		if !strings.Contains(last, "FINAL-SUMMARY") {
			t.Errorf("pty=%v: last line ends %q, want FINAL-SUMMARY", pty, last[max(0, len(last)-40):])
		}
		mu.Unlock()
	}
}
