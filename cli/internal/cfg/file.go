package cfg

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/BurntSushi/toml"
)

// File mirrors the .fernsicht.toml schema documented in CLI plan §5.3.
// Every field is optional; zero values mean "use built-in defaults."
type File struct {
	Detection DetectionSection `toml:"detection"`
	Jobs      JobsSection      `toml:"jobs"`
	Notify    NotifySection    `toml:"notify"`
	Cards     CardsSection     `toml:"cards"`
}

// NotifySection configures alerts (`fernsicht notify`). A job alerts
// only through the channels set here, or the per-run --on-end.
type NotifySection struct {
	NtfyURL     string   `toml:"ntfy_url"`     // ntfy topic URL, e.g. https://ntfy.sh/fernsicht-...
	Desktop     bool     `toml:"desktop"`      // desktop notifications
	Webhook     string   `toml:"webhook"`      // POST the job record as JSON
	Command     string   `toml:"command"`      // shell command, alert in FERNSICHT_* env
	On          []string `toml:"on"`           // failed, stalled, succeeded, canceled
	MinDuration string   `toml:"min_duration"` // skip end alerts for shorter jobs, e.g. "1m"
}

// CardsSection limits the text agents write on job cards (0 = default).
type CardsSection struct {
	Goal       int `toml:"goal"`        // characters
	Expect     int `toml:"expect"`      // characters
	WhenDone   int `toml:"when_done"`   // characters
	Note       int `toml:"note"`        // characters per note
	NotesShown int `toml:"notes_shown"` // notes on the text card
	MaxNotes   int `toml:"max_notes"`   // notes per job
}

// JobsSection configures the local job store used by `run`.
type JobsSection struct {
	StateDir   string `toml:"state_dir"`   // job store location
	StallAfter string `toml:"stall_after"` // stall window floor, e.g. "10m"
	// BusySilentAfter: warn once when a job keeps a CPU busy but prints
	// nothing this long ("1h" default, "0" never).
	BusySilentAfter string   `toml:"busy_silent_after"`
	RetentionDays   int      `toml:"retention_days"` // prune finished jobs older than this
	LogCapMB        int      `toml:"log_cap_mb"`     // per-job output.log cap
	ErrorPatterns   []string `toml:"error_patterns"` // extra error-line regexes
}

// DetectionSection covers parser tuning + custom Tier-3 patterns.
type DetectionSection struct {
	DisableBuiltin bool           `toml:"disable_builtin"`
	Patterns       []PatternEntry `toml:"patterns"`
}

// PatternEntry is one user-supplied custom regex.
type PatternEntry struct {
	Name         string `toml:"name"`
	Regex        string `toml:"regex"`
	ValueCapture int    `toml:"value_capture"` // 1-indexed
	NCapture     int    `toml:"n_capture"`
	TotalCapture int    `toml:"total_capture"`
}

// Load reads a .fernsicht.toml from path. Returns ErrConfigNotFound
// when the file doesn't exist; other errors propagate.
func Load(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if isPathNotExist(err) {
			return nil, ErrConfigNotFound
		}
		return nil, fmt.Errorf("cfg: read %q: %w", path, err)
	}
	var f File
	if err := toml.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("cfg: parse %q: %w", path, err)
	}
	f.Jobs.StateDir = resolveDir(f.Jobs.StateDir, path)
	return &f, nil
}

// resolveDir makes a config path absolute: "~" is the home directory,
// and a relative path is relative to the config file's folder (so a
// project's .fernsicht.toml means the same store from every subfolder).
func resolveDir(p, configPath string) string {
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") || (runtime.GOOS == "windows" && strings.HasPrefix(p, `~\`)) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[1:])
		}
	}
	// Rooted paths stay as written: on Windows "/srv/x" has no drive
	// letter, so it is not absolute, but it is not relative either.
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || filepath.VolumeName(p) != "" {
		return p
	}
	base := filepath.Dir(configPath)
	if abs, err := filepath.Abs(base); err == nil {
		base = abs
	}
	return filepath.Join(base, p)
}

// ErrConfigNotFound signals "no .fernsicht.toml at this path."
// Callers can use it to fall back to defaults silently.
var ErrConfigNotFound = errors.New("cfg: no config file found")

// SearchAndLoad implements the CLI plan §5.3 search order:
//
//  1. Explicit --config / FERNSICHT_CONFIG (already resolved by caller
//     and passed as `explicit`; empty means "no override")
//  2. ./.fernsicht.toml, walking up to $HOME
//  3. $XDG_CONFIG_HOME/fernsicht/config.toml (default ~/.config/...)
//
// Returns (config, sourcePath, nil) on success. (nil, "", nil) when
// nothing's found — caller falls back to defaults silently.
func SearchAndLoad(explicit string) (*File, string, error) {
	if explicit != "" {
		f, err := Load(explicit)
		if err != nil {
			return nil, "", err
		}
		return f, explicit, nil
	}

	// Walk up from cwd to $HOME (or until we hit /).
	cwd, err := os.Getwd()
	if err == nil {
		home, _ := os.UserHomeDir()
		dir := cwd
		for {
			path := filepath.Join(dir, ".fernsicht.toml")
			if f, err := Load(path); err == nil {
				return f, path, nil
			} else if !errors.Is(err, ErrConfigNotFound) {
				return nil, "", err
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			if dir == home && home != "" {
				break
			}
			dir = parent
		}
	}

	// $XDG_CONFIG_HOME/fernsicht/config.toml (or ~/.config/fernsicht/config.toml)
	xdgPath := xdgConfigPath()
	if xdgPath != "" {
		f, err := Load(xdgPath)
		if err == nil {
			return f, xdgPath, nil
		}
		if !errors.Is(err, ErrConfigNotFound) {
			return nil, "", err
		}
	}

	return nil, "", nil
}

// UserConfigPath is the per-user config file,
// $XDG_CONFIG_HOME/fernsicht/config.toml (default ~/.config/...), or ""
// when there is no home directory.
func UserConfigPath() string { return xdgConfigPath() }

// IsZero reports whether no [notify] key is set.
func (n NotifySection) IsZero() bool {
	return n.NtfyURL == "" && !n.Desktop && n.Webhook == "" && n.Command == "" &&
		n.On == nil && n.MinDuration == ""
}

func xdgConfigPath() string {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Join(dir, "fernsicht", "config.toml")
}

func isPathNotExist(err error) bool {
	if err == nil {
		return false
	}
	if os.IsNotExist(err) {
		return true
	}
	var pErr *fs.PathError
	if errors.As(err, &pErr) {
		return os.IsNotExist(pErr.Err)
	}
	return false
}
