package job

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// A job.json damaged by a crash, a full disk or a hand edit must give
// an error or a record, never a panic, in Read, Assess and Digest.
func FuzzReadRecord(f *testing.F) {
	f.Add([]byte(`{"schema":1,"id":1,"state":"running","command":["sleep","9"]}`))
	f.Add([]byte(`{"schema":1,"id":1,"state":"failed","exit":{"code":2},"progress":{"value":0.5}}`))
	f.Add([]byte(`{"id":1,"state":"succeeded","ended_at":"2026-01-01T00:00:00Z","errors":null,"tail":null}`))
	f.Add([]byte(`{`))
	f.Fuzz(func(t *testing.T, data []byte) {
		dir := t.TempDir()
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		jd := filepath.Join(dir, "jobs", strconv.Itoa(1))
		if err := os.MkdirAll(jd, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(jd, "job.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
		rec, err := s.Read(1)
		if err != nil {
			return
		}
		now := time.Now()
		a := Assess(*rec, now, Probe{})
		_ = Digest(a, "host", now)
	})
}
