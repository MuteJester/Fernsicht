package wrap

import (
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// After the command exits, Run keeps passing its output on until the
// output is quiet for drainGrace, or for drainCap in all. A background
// child that inherited the pty or the pipes can keep them open for as
// long as it lives; past that Run stops reading and returns, so the
// job ends when its command does. Output still moving (a slow terminal
// taking the command's last lines) keeps the grace open.
const (
	drainGrace = 2 * time.Second
	drainCap   = 30 * time.Second
)

var errGateClosed = errors.New("wrap: output no longer recorded")

// gate passes writes to a pump until shut. Once shut returns, no write
// or flush is in flight and none will start, so the pump's callbacks
// never run after Run returns. A reader still blocked on the source
// gets errGateClosed on its next write and stops.
type gate struct {
	mu     sync.Mutex
	w      io.Writer
	closed bool
	writes atomic.Int64 // writes started or still running; the drain watches both
	busy   atomic.Int32
}

func (g *gate) Write(p []byte) (int, error) {
	g.writes.Add(1)
	g.busy.Add(1)
	defer g.busy.Add(-1)
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return 0, errGateClosed
	}
	return g.w.Write(p)
}

// do runs f unless the gate is shut.
func (g *gate) do(f func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.closed {
		f()
	}
}

// shut runs final (typically the pump's Flush) unless already shut,
// then closes the gate.
func (g *gate) shut(final func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.closed {
		final()
		g.closed = true
	}
}

// waitOrGrace waits for done, or until the gates have been idle (no
// write started or running) for drainGrace, or for drainCap, whichever
// is first.
func waitOrGrace(done <-chan struct{}, gates ...*gate) {
	activity := func() (n int64, busy bool) {
		for _, g := range gates {
			n += g.writes.Load()
			busy = busy || g.busy.Load() > 0
		}
		return n, busy
	}
	cap := time.After(drainCap)
	tick := time.NewTicker(drainGrace / 8)
	defer tick.Stop()
	last, _ := activity()
	quietSince := time.Now()
	for {
		select {
		case <-done:
			return
		case <-cap:
			return
		case now := <-tick.C:
			if n, busy := activity(); n != last || busy {
				last, quietSince = n, now
			} else if now.Sub(quietSince) >= drainGrace {
				return
			}
		}
	}
}
