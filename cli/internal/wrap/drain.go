package wrap

import (
	"errors"
	"io"
	"sync"
	"time"
)

// drainGrace is how long Run keeps reading the command's output after
// the command exits. A background child that inherited the pty or the
// pipes can keep them open for as long as it lives; past the grace Run
// stops recording and returns, so the job ends when its command does.
const drainGrace = 2 * time.Second

var errGateClosed = errors.New("wrap: output no longer recorded")

// gate passes writes to a pump until shut. Once shut returns, no write
// or flush is in flight and none will start, so the pump's callbacks
// never run after Run returns. A reader still blocked on the source
// gets errGateClosed on its next write and stops.
type gate struct {
	mu     sync.Mutex
	w      io.Writer
	closed bool
}

func (g *gate) Write(p []byte) (int, error) {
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

// waitOrGrace waits for done, or for drainGrace, whichever is first.
func waitOrGrace(done <-chan struct{}) {
	select {
	case <-done:
	case <-time.After(drainGrace):
	}
}
