//go:build unix

package cpu

import (
	"os/exec"
	"runtime"
	"testing"
	"time"
)

// A shell that keeps a core busy through short-lived children: their
// time must count once they are reaped.
func TestTreeTimeCountsReapedChildren(t *testing.T) {
	if runtime.GOOS == "darwin" {
		t.Skip("macOS ps cannot report reaped children's time (-S has no effect)")
	}
	cmd := exec.Command("sh", "-c", "while :; do /bin/sh -c 'i=0; while [ $i -lt 300 ]; do i=$((i+1)); done'; done")
	if d := growth(t, cmd); d < 300*time.Millisecond {
		t.Errorf("forking child loop used %v in 1s, want >= 300ms", d)
	}
}
