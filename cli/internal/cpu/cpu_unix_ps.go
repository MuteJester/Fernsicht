//go:build unix && !linux

package cpu

import (
	"context"
	"os/exec"
	"sync"
	"time"
)

// psTimeout bounds one ps run: a hung ps must not hold the supervisor.
const psTimeout = 5 * time.Second

var (
	psMu sync.Mutex
	ps   psReader
)

func table() ([]Proc, error) {
	psMu.Lock()
	defer psMu.Unlock()
	return ps.table(func(args []string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), psTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, "ps", args...)
		cmd.WaitDelay = time.Second
		return cmd.Output()
	})
}
