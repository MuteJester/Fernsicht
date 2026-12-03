package job

import (
	"bytes"
	"flag"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/parse"
	"github.com/MuteJester/fernsicht/cli/internal/wrap"
)

var update = flag.Bool("update", false, "rewrite golden files")

// replay feeds a fixture through the real parse pipeline into a Recorder
// (1 s of fake clock per line) and returns the final digest.
func replay(t *testing.T, fixture []byte) string {
	t.Helper()
	first, body, _ := bytes.Cut(fixture, []byte("\n"))
	hdr := strings.TrimSpace(string(first))
	if !strings.HasPrefix(hdr, "#outcome exit=") {
		t.Fatalf("fixture must start with #outcome exit=N, got %q", hdr)
	}
	code, err := strconv.Atoi(strings.TrimPrefix(hdr, "#outcome exit="))
	if err != nil {
		t.Fatal(err)
	}

	st := newStore(t)
	clk := &fakeClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	rec := &Record{Name: "replay", Command: []string{"cmd"}, State: StateStarting,
		StartedAt: clk.Now(), HeartbeatAt: clk.Now(), Host: "testhost"}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	rec.LogPath = filepath.Join(st.JobDir(rec.ID), headFile)
	r, err := NewRecorder(RecorderOptions{Store: st, Record: rec, Now: clk.Now, ErrLog: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	r.Started(1)
	p := &wrap.Pump{
		Forward:      io.Discard,
		Registry:     parse.NewRegistry(),
		Confidence:   parse.NewConfidence(parse.ConfidenceConfig{}),
		TUI:          &parse.TUI{},
		MagicEnabled: true,
		OnTick:       r.OnTick,
		OnLine:       r.OnLine,
		OnLifecycle:  r.OnLifecycle,
	}
	for len(body) > 0 {
		i := bytes.IndexAny(body, "\r\n")
		if i < 0 {
			i = len(body) - 1
		}
		clk.Add(time.Second)
		p.Write(body[:i+1])
		body = body[i+1:]
	}
	p.Flush()
	clk.Add(time.Second)
	final := r.Finish(Outcome{ExitCode: code})

	a := Assess(final, clk.Now(), Probe{Host: final.Host, PIDAlive: func(int) bool { return true }})
	out := Digest(a, final.Host, clk.Now())
	out = strings.ReplaceAll(out, st.JobDir(final.ID)+string(filepath.Separator), "<dir>/")
	return strings.ReplaceAll(out, st.JobDir(final.ID), "<dir>") + "\n"
}

func TestReplayGolden(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "replay", "*.txt"))
	if err != nil || len(files) < 6 {
		t.Fatalf("fixtures: %v (%d found)", err, len(files))
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".txt")
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			got := replay(t, raw)
			golden := strings.TrimSuffix(f, ".txt") + ".golden"
			if *update {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("missing golden (run with -update): %v", err)
			}
			if got != string(want) {
				t.Errorf("digest mismatch\n--- got ---\n%s--- want ---\n%s", got, want)
			}
		})
	}
}
