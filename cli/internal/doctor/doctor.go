// Package doctor self-diagnoses common installation and environment
// issues so users can resolve them without filing an issue.
//
// Each Check is a small unit that returns a Result. The doctor
// runner runs them in order and prints a colored PASS/WARN/FAIL line
// per check. Exit status: 0 when every check passed (or only
// warned), 1 if anything FAILed. Nothing here touches the network.
//
// Adding a new check: define a Check with a Name and a Run func.
// Append to DefaultChecks(). Tests in doctor_test.go cover each
// individual check via direct invocation.
package doctor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/cfg"
	"github.com/MuteJester/fernsicht/cli/internal/job"
	"github.com/MuteJester/fernsicht/cli/internal/notify"
	"github.com/creack/pty"
)

// Status is the outcome of a single check.
type Status int

const (
	StatusPass Status = iota
	StatusWarn
	StatusFail
	StatusSkip // not applicable on this platform
)

func (s Status) String() string {
	switch s {
	case StatusPass:
		return "PASS"
	case StatusWarn:
		return "WARN"
	case StatusFail:
		return "FAIL"
	case StatusSkip:
		return "SKIP"
	}
	return "?"
}

// Result is what a Check returns.
type Result struct {
	Status Status
	Detail string // one-line free text shown after the status
	Hint   string // actionable suggestion when not PASS
}

// Check describes one diagnostic.
type Check struct {
	Name string
	Run  func(ctx context.Context) Result
}

// Config tunes the diagnostics.
type Config struct {
	StateDir string // resolved job state directory
	Exe      string // fernsicht binary used for the detached-start check (default: this one)
	Notify   *cfg.NotifySection
}

func (c Config) defaults() Config {
	if c.Exe == "" {
		c.Exe, _ = os.Executable()
	}
	return c
}

// DefaultChecks returns the standard diagnostic suite.
func DefaultChecks(cfg Config) []Check {
	c := cfg.defaults()
	return []Check{
		{Name: "state directory", Run: c.checkStateDir},
		{Name: "detached start", Run: c.checkDetachedStart},
		{Name: "pty allocation", Run: c.checkPty},
		{Name: "alerts", Run: c.checkNotify},
	}
}

// --- Individual checks -----------------------------------------------

func (c Config) checkStateDir(_ context.Context) Result {
	dir := c.StateDir
	if dir == "" {
		return Result{StatusFail, "state directory could not be resolved",
			"set FERNSICHT_STATE_DIR or pass --state-dir"}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Result{StatusFail, fmt.Sprintf("%s: %v", dir, err),
			"the state directory is not writable; set FERNSICHT_STATE_DIR to a writable path"}
	}
	f, err := os.CreateTemp(dir, ".doctor-*")
	if err != nil {
		return Result{StatusFail, fmt.Sprintf("%s: %v", dir, err),
			"the state directory is not writable; set FERNSICHT_STATE_DIR to a writable path"}
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	if runtime.GOOS != "windows" {
		info, err := os.Stat(dir)
		if err != nil {
			return Result{StatusFail, fmt.Sprintf("%s: %v", dir, err), ""}
		}
		if mode := info.Mode().Perm(); mode != 0o700 {
			return Result{StatusWarn, fmt.Sprintf("%s (mode %04o, want 0700)", dir, mode),
				"job output may be readable by other users; run: chmod 700 " + dir}
		}
	}
	return Result{StatusPass, dir + " (writable, 0700)", ""}
}

// detachedStartBudget is how long a detached demo job gets to succeed.
const detachedStartBudget = 5 * time.Second

// detachedCheckArgs runs the demo worker as a quiet detached job in
// state: no alerts and no message to an agent session, since the store
// is deleted when the check ends.
func detachedCheckArgs(exe, state string) []string {
	return []string{"run", "-d", "--quiet", "--no-notify", "--no-wake", "--name", "doctor-check",
		"--state-dir", state, "--", exe, "__demo-worker"}
}

func (c Config) checkDetachedStart(ctx context.Context) Result {
	if c.Exe == "" {
		return Result{StatusWarn, "could not resolve executable path", ""}
	}
	tmp, err := os.MkdirTemp("", "fernsicht-doctor-")
	if err != nil {
		return Result{StatusFail, err.Error(), "no writable temporary directory; set TMPDIR to one"}
	}
	defer os.RemoveAll(tmp)
	state := filepath.Join(tmp, "state")

	cmd := exec.CommandContext(ctx, c.Exe, detachedCheckArgs(c.Exe, state)...)
	cmd.Env = append(os.Environ(), "FERNSICHT_DEMO_STEPS=1", "FERNSICHT_DEMO_INTERVAL_MS=10")
	if out, err := cmd.CombinedOutput(); err != nil {
		return Result{StatusFail, fmt.Sprintf("run -d failed: %v: %s", err, strings.TrimSpace(string(out))),
			"the detached supervisor could not start; check that the binary is executable and the disk is writable"}
	}
	st, err := job.Open(state)
	if err != nil {
		return Result{StatusFail, err.Error(), ""}
	}
	deadline := time.Now().Add(detachedStartBudget)
	last := "no job record"
	for time.Now().Before(deadline) {
		if rec, err := st.Read(1); err == nil {
			last = string(rec.State)
			if rec.State.Terminal() {
				if rec.State == job.StateSucceeded {
					return Result{StatusPass, "detached job ended succeeded", ""}
				}
				break
			}
		}
		select {
		case <-ctx.Done():
			return Result{StatusFail, "interrupted", ""}
		case <-time.After(50 * time.Millisecond):
		}
	}
	return Result{StatusFail, "detached job ended " + last + ", want succeeded within 5s",
		"detached start is broken here; try `fernsicht run -d -- true` and see supervisor.log in the job directory"}
}

func (c Config) checkPty(_ context.Context) Result {
	if runtime.GOOS == "windows" {
		return Result{StatusSkip, "ConPTY support tested separately on Windows", ""}
	}
	cmd := exec.Command("true")
	master, err := pty.Start(cmd)
	if err != nil {
		return Result{StatusWarn, err.Error(),
			"this environment cannot allocate ptys (sandbox?); run jobs with --no-pty"}
	}
	_ = master.Close()
	_ = cmd.Wait()
	return Result{StatusPass, "/dev/pts allocation succeeded", ""}
}

// checkNotify reports the alert channels. It sends nothing; that is
// `fernsicht notify test`.
func (c Config) checkNotify(_ context.Context) Result {
	chans, _, _, err := notify.PlanFromConfig(c.Notify)
	if err != nil {
		return Result{StatusFail, err.Error(), "fix the [notify] table in your config"}
	}
	if len(chans) == 0 {
		return Result{StatusPass, "none set up (optional): fernsicht notify setup", ""}
	}
	var names []string
	for _, ch := range chans {
		names = append(names, ch.Name())
	}
	if c.Notify.Desktop && runtime.GOOS == "linux" {
		if _, err := exec.LookPath("notify-send"); err != nil {
			return Result{StatusWarn, strings.Join(names, ", "),
				"desktop = true but notify-send is not on PATH (install libnotify-bin)"}
		}
	}
	return Result{StatusPass, strings.Join(names, ", "), ""}
}

// --- Runner --------------------------------------------------------

// Runner executes Checks and prints a per-check colored line to w.
// Returns the worst status seen (PASS < WARN < FAIL).
type Runner struct {
	Out     io.Writer
	NoColor bool
}

// Run executes every check in order. ctx applies a per-check budget.
func (r *Runner) Run(ctx context.Context, checks []Check) Status {
	if r.Out == nil {
		r.Out = os.Stdout
	}

	worst := StatusPass
	for _, ch := range checks {
		cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		res := ch.Run(cctx)
		cancel()

		r.print(ch.Name, res)
		if !r.NoColor {
			// blank line readability for FAILs only
			if res.Status == StatusFail || res.Status == StatusWarn {
				if res.Hint != "" {
					fmt.Fprintf(r.Out, "    hint: %s\n", res.Hint)
				}
			}
		} else if res.Hint != "" && (res.Status == StatusFail || res.Status == StatusWarn) {
			fmt.Fprintf(r.Out, "    hint: %s\n", res.Hint)
		}

		if res.Status != StatusSkip && res.Status > worst { // a skipped check never raises the result
			worst = res.Status
		}
	}
	return worst
}

func (r *Runner) print(name string, res Result) {
	tag := res.Status.String()
	if !r.NoColor {
		switch res.Status {
		case StatusPass:
			tag = "\x1b[32mPASS\x1b[0m"
		case StatusWarn:
			tag = "\x1b[33mWARN\x1b[0m"
		case StatusFail:
			tag = "\x1b[31mFAIL\x1b[0m"
		case StatusSkip:
			tag = "\x1b[2mSKIP\x1b[0m"
		}
	}
	fmt.Fprintf(r.Out, "  [%s]  %-25s  %s\n", tag, name, res.Detail)
}

// ErrSomeFailed indicates at least one check returned FAIL. Used by
// the doctor command to set a non-zero exit code.
var ErrSomeFailed = errors.New("doctor: one or more checks failed")
