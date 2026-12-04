//go:build unix

package cpu

import (
	"os/exec"
	"testing"
	"time"
)

// A shell that keeps a core busy through short-lived children: their
// time must count once they are reaped.
func TestTreeTimeCountsReapedChildren(t *testing.T) {
	cmd := exec.Command("sh", "-c", "while :; do /bin/sh -c 'i=0; while [ $i -lt 300 ]; do i=$((i+1)); done'; done")
	if d := growth(t, cmd); d < 200*time.Millisecond {
		t.Errorf("forking child loop used %v in 600ms, want >= 200ms", d)
	}
}
