package parse

import (
	"sync"
	"time"
)

// Confidence implements the parser-locking heuristic from CLI plan
// §5.4. The problem it solves: any single regex match could be a
// coincidence (e.g., a Make line `[1/2] Compiling foo.o` shouldn't
// drive the bar). We require a parser to "earn" the right to tick by
// matching multiple times in a sliding window before we believe it.
//
// State machine (per session):
//
//   1. UNLOCKED: any parser may match. Each match is recorded.
//   2. When some parser P crosses Threshold matches in Window,
//      promote P to ACTIVE. Discard counters for other parsers.
//   3. ACTIVE: only P's matches produce ticks. Other parsers'
//      matches are silently ignored.
//   4. If P doesn't match for UnlockAfter, return to UNLOCKED.
//      Counters reset.
//
// The wrap layer holds one Confidence per session and consults it
// before recording a Tier-1 match.
//
// Magic-prefix matches BYPASS confidence — explicit user intent
// always wins.

// ConfidenceConfig is the tunable. Defaults match plan §5.4.
type ConfidenceConfig struct {
	// Threshold is the default number of matches a parser needs in
	// the rolling window before it locks in. Per-parser overrides
	// (PerParserThreshold) take precedence.
	Threshold int

	// PerParserThreshold lets noisier parsers require more evidence.
	// Default: bare-percent → 3 (any log line mentioning "X%" matches
	// it, so 2 unrelated mentions could otherwise lock).
	PerParserThreshold map[string]int

	// Window is how far back we count matches when deciding to lock.
	Window time.Duration

	// SlowWindow lets a slow job lock too: the parser's last Threshold
	// matches inside it lock when they are consistent (one total and a
	// rising count, or a rising fraction when there is no total).
	SlowWindow time.Duration

	// UnlockAfter is the silence of the active parser after which
	// another parser may collect matches and take over. The active
	// parser itself keeps ticking however long it was silent.
	UnlockAfter time.Duration
}

// DefaultConfidenceConfig is what production code uses. Tunable per
// §5.3 in Phase 4.
func DefaultConfidenceConfig() ConfidenceConfig {
	return ConfidenceConfig{
		Threshold: 2,
		PerParserThreshold: map[string]int{
			// bare-percent is the noisiest — log lines like
			// "error rate: 42%" and "Allocating 85%" both match.
			// Require 3 matches in window before trusting it.
			"bare-percent": 3,
		},
		Window:      5 * time.Second,
		SlowWindow:  10 * time.Minute,
		UnlockAfter: 30 * time.Second,
	}
}

// thresholdFor returns the threshold for parserName, falling back to
// the default if no per-parser override.
func (c *ConfidenceConfig) thresholdFor(parserName string) int {
	if t, ok := c.PerParserThreshold[parserName]; ok && t > 0 {
		return t
	}
	return c.Threshold
}

type confMatch struct {
	t  time.Time
	tk Tick
}

// Confidence tracks lock state for one session.
//
// Safe for concurrent use: stdout and stderr pumps in pipe mode each
// call Match from their own goroutines and share the same Confidence
// instance. The mutex serializes; contention is negligible (one
// Match per parsed line).
type Confidence struct {
	mu     sync.Mutex
	cfg    ConfidenceConfig
	active string                 // empty = unlocked
	hist   map[string][]confMatch // parser → recent matches
	last   time.Time              // last match for active parser
}

// NewConfidence builds a Confidence with the given config (or default
// if zero-value).
func NewConfidence(cfg ConfidenceConfig) *Confidence {
	if cfg.Threshold == 0 && cfg.Window == 0 && cfg.UnlockAfter == 0 {
		cfg = DefaultConfidenceConfig()
	}
	if cfg.PerParserThreshold == nil {
		cfg.PerParserThreshold = DefaultConfidenceConfig().PerParserThreshold
	}
	return &Confidence{
		cfg:  cfg,
		hist: map[string][]confMatch{},
	}
}

// Match records that parser parserName matched tk at time t. Returns
// true if this match should produce a real tick (parser is or just
// became active).
//
// Caller invokes this AFTER the parser regex matches; Match decides
// whether to actually act on it.
//
// Safe to call concurrently — internally serialized.
func (c *Confidence) Match(parserName string, tk Tick, t time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.active != "" {
		// The active parser always ticks, however long it was silent:
		// a slow job prints its progress line every few minutes.
		if c.active == parserName {
			c.last = t
			return true
		}
		// Another parser is swallowed while the active one is recent.
		if t.Sub(c.last) <= c.cfg.UnlockAfter {
			return false
		}
		// The active one went quiet: let this parser earn the lock.
	}

	keep := c.cfg.Window
	if c.cfg.SlowWindow > keep {
		keep = c.cfg.SlowWindow
	}
	ms := c.hist[parserName]
	for len(ms) > 0 && t.Sub(ms[0].t) > keep {
		ms = ms[1:]
	}
	ms = append(ms, confMatch{t: t, tk: tk})
	c.hist[parserName] = ms

	n := c.cfg.thresholdFor(parserName)
	if !c.fastLock(ms, n, t) && !c.slowLock(ms, n, t) {
		return false
	}
	c.active = parserName
	c.last = t
	// Don't carry any history into the active phase.
	for k := range c.hist {
		delete(c.hist, k)
	}
	return true
}

// fastLock: at least n matches inside Window.
func (c *Confidence) fastLock(ms []confMatch, n int, t time.Time) bool {
	in := 0
	for _, m := range ms {
		if t.Sub(m.t) <= c.cfg.Window {
			in++
		}
	}
	return in >= n
}

// slowLock: the last n matches lie inside SlowWindow and are consistent.
func (c *Confidence) slowLock(ms []confMatch, n int, t time.Time) bool {
	if c.cfg.SlowWindow <= 0 || n < 2 || len(ms) < n {
		return false
	}
	last := ms[len(ms)-n:]
	if t.Sub(last[0].t) > c.cfg.SlowWindow {
		return false
	}
	for i := 1; i < len(last); i++ {
		a, b := last[i-1].tk, last[i].tk
		switch {
		case a.Total > 0 && b.Total == a.Total && b.N > a.N:
		case a.Total == 0 && b.Total == 0 && b.Value > a.Value:
		default:
			return false
		}
	}
	return true
}

// Active returns the currently locked parser's name, or "" if none.
// For diagnostics / status display.
func (c *Confidence) Active() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.active
}
