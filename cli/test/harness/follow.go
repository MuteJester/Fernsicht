//go:build unix

package harness

import (
	"os"
	"testing"
	"time"
)

// WaitFile waits until path exists and is not empty, and returns it.
func WaitFile(t *testing.T, path string, d time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
			return string(b)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s never written", path)
	return ""
}
