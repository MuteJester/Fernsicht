package harness

import (
	"path/filepath"
	"strconv"
	"testing"

	"github.com/MuteJester/fernsicht/cli/internal/card"
)

func ReadCard(t *testing.T, dir string, id int) card.Card {
	t.Helper()
	c, err := card.Read(filepath.Join(dir, "jobs", itoaID(id)))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func itoaID(id int) string { return strconv.Itoa(id) }

// StartSleeper starts `run -d` of a sleeping job with a goal.
func StartSleeper(t *testing.T, dir string, extra ...string) {
	t.Helper()
	args := append([]string{"run", "-d", "--name", "sl", "--goal", "g1"}, extra...)
	args = append(args, "--", "sleep", "30")
	if _, errOut, code := RunIn(t, dir, args...); code != 0 {
		t.Fatalf("run -d exit %d: %s", code, errOut)
	}
	t.Cleanup(func() { RunIn(t, dir, "stop", "1") })
}
