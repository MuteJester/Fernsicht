package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/cfg"
	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// Job defaults (docs/job-format.md).
const (
	defaultStallAfter    = 10 * time.Minute
	defaultBusySilent    = time.Hour
	defaultRetentionDays = 30
)

// loadConfig loads .fernsicht.toml: the explicit path if given, else
// the usual search. A missing config is not an error (nil, nil).
func loadConfig(explicit string) (*cfg.File, error) {
	f, _, err := cfg.SearchAndLoad(explicit)
	return f, err
}

// loadConfigQuiet is loadConfig for settings with defaults: a config
// that fails to load (already reported by openForRead) gives nil.
func loadConfigQuiet(explicit string) *cfg.File {
	f, _ := loadConfig(explicit)
	return f
}

// openStore resolves the state directory (flag > FERNSICHT_STATE_DIR >
// [jobs] state_dir > XDG default) and opens the job store there.
func openStore(flagDir string, c *cfg.File) (*job.Store, error) {
	var confDir string
	if c != nil {
		confDir = c.Jobs.StateDir
	}
	dir, err := job.ResolveStateDir(flagDir, confDir)
	if err != nil {
		return nil, err
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return job.Open(dir)
}

// openExistingStore is openStore for readers that must not create the
// state directory; it fails when there is none.
func openExistingStore(flagDir string, c *cfg.File) (*job.Store, error) {
	var confDir string
	if c != nil {
		confDir = c.Jobs.StateDir
	}
	dir, err := job.ResolveStateDir(flagDir, confDir)
	if err != nil {
		return nil, err
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return job.OpenExisting(dir)
}

// retention is how long finished jobs are kept.
func retention(c *cfg.File) time.Duration {
	days := defaultRetentionDays
	if c != nil && c.Jobs.RetentionDays > 0 {
		days = c.Jobs.RetentionDays
	}
	return time.Duration(days) * 24 * time.Hour
}

// localHost is this machine's hostname ("" if unknown).
func localHost() string {
	h, _ := os.Hostname()
	return h
}

// assessNow reads the live view of rec.
func assessNow(rec job.Record) job.Record {
	return job.Assess(rec, time.Now(), job.LocalProbe())
}

// readerView is what readers show for rec: assessed now, with the
// seen/stop marker mirrors filled in.
func readerView(st *job.Store, rec job.Record) job.Record {
	return st.WithMarkers(assessNow(rec))
}

// printDigest writes the digest of an assessed record.
func printDigest(w io.Writer, rec job.Record) {
	fmt.Fprintln(w, job.Digest(rec, localHost(), time.Now()))
}

// terminalExitCode maps a finished job to the exit code `run -d`
// returns when the job ended inside the startup window: succeeded 0,
// spawn failure 254, recording unavailable 255 (the supervisor set
// `error`; a command's own exit 255 is a plain failure), other failure
// 1, canceled or lost 2.
func terminalExitCode(rec job.Record) int {
	switch rec.State {
	case job.StateSucceeded:
		return 0
	case job.StateFailed:
		if rec.Exit != nil && rec.Exit.Code == 254 {
			return 254
		}
		if rec.Exit != nil && rec.Exit.Code == 255 && rec.Error != "" {
			return 255
		}
		return 1
	}
	return 2
}
