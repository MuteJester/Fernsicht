package card

import (
	"path/filepath"
	"strconv"
	"time"
)

// Follower is one push registration: who wants a message, how, and on
// what condition. A Removed line cancels earlier ones with the same
// By, Route and Target.
type Follower struct {
	At      time.Time `json:"at"`
	By      Who       `json:"by"`
	Route   string    `json:"route"`  // codex, notify or command
	Target  string    `json:"target"` // codex thread id or command text
	Until   string    `json:"until"`  // done, stalled, progress:F or match:RE
	Removed bool      `json:"removed,omitempty"`
}

// Key identifies a follower's one delivery: each registration gets its
// own message, so following again after one was delivered works.
func (f Follower) Key() string {
	return f.By.Kind + "\x00" + f.By.Session + "\x00" + f.Route + "\x00" + f.Target + "\x00" + f.Until +
		"\x00" + strconv.FormatInt(f.At.UnixNano(), 10)
}

func (f Follower) sameTarget(o Follower) bool {
	return f.By.Same(o.By) && f.Route == o.Route && f.Target == o.Target
}

// AddFollower appends a registration or a removal.
func AddFollower(dir string, f Follower) error {
	if f.At.IsZero() {
		f.At = time.Now()
	}
	return appendLine(filepath.Join(dir, followersFile), f)
}

// Followers replays the registrations into the current set, oldest
// first.
func Followers(dir string) ([]Follower, error) {
	all, err := readLines[Follower](filepath.Join(dir, followersFile))
	if err != nil {
		return nil, err
	}
	var cur []Follower
	for _, f := range all {
		if f.Removed {
			kept := cur[:0]
			for _, c := range cur {
				if !c.sameTarget(f) {
					kept = append(kept, c)
				}
			}
			cur = kept
			continue
		}
		cur = append(cur, f)
	}
	return cur, nil
}

type delivery struct {
	At  time.Time `json:"at"`
	Key string    `json:"key"`
}

// MarkDelivered records that the follower with key got its message.
func MarkDelivered(dir, key string, at time.Time) error {
	return appendLine(filepath.Join(dir, deliveredFile), delivery{At: at, Key: key})
}

// Delivered is the set of keys already delivered.
func Delivered(dir string) (map[string]bool, error) {
	ds, err := readLines[delivery](filepath.Join(dir, deliveredFile))
	if err != nil {
		return nil, err
	}
	m := map[string]bool{}
	for _, d := range ds {
		m[d.Key] = true
	}
	return m, nil
}
