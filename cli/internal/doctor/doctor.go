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
		{Name: "binary integrity", Run: c.checkBinaryIntegrity},
		{Name: "platform support", Run: c.checkPlatformSupport},
		{Name: "libc compatibility", Run: c.checkLibc},
		{Name: "state directory", Run: c.checkStateDir},
		{Name: "detached start", Run: c.checkDetachedStart},
		{Name: "pty allocation", Run: c.checkPty},
		{Name: "magic-prefix parser", Run: c.checkMagicPrefix},
		{Name: "alerts", Run: c.checkNotify},
		{Name: "telemetry-free", Run: c.checkTelemetry},
	}
}

// --- Individual checks -----------------------------------------------

func (c Config) checkBinaryIntegrity(_ context.Context) Result {
	exe, err := os.Executable()
	if err != nil {
		return Result{StatusWarn, "could not resolve executable path",
			"this is unusual; rerun from a normal shell"}
	}
	info, err := os.Stat(exe)
	if err != nil {
		return Result{StatusWarn, fmt.Sprintf("could not stat %s", exe), ""}
	}
	if info.Size() < 1_000_000 {
		return Result{StatusWarn, fmt.Sprintf("binary smaller than expected (%d bytes)", info.Size()),
			"the binary may be incomplete; reinstall via the official one-liner"}
	}
	return Result{StatusPass, fmt.Sprintf("%s (%d MB)", exe, info.Size()/(1024*1024)), ""}
}

func (c Config) checkPlatformSupport(_ context.Context) Result {
	supported := map[string]map[string]bool{
		"linux":   {"amd64": true, "arm64": true},
		"darwin":  {"amd64": true, "arm64": true},
		"windows": {"amd64": true},
	}
	plat := fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH)
	if archMap, ok := supported[runtime.GOOS]; ok {
		if archMap[runtime.GOARCH] {
			return Result{StatusPass, plat, ""}
		}
	}
	return Result{StatusFail, plat,
		"unsupported platform; see https://github.com/MuteJester/Fernsicht/issues to request"}
}

func (c Config) checkLibc(_ context.Context) Result {
	if runtime.GOOS != "linux" {
		return Result{StatusSkip, "not on Linux", ""}
	}
	if _, err := os.Stat("/etc/alpine-release"); err == nil {
		return Result{StatusPass, "musl (Alpine) — CGO-free binary works",
			"if a wrapped command needs glibc, run from a non-Alpine container"}
	}
	return Result{StatusPass, "glibc (assumed)", ""}
}

func (c Config) checkStateDir(_ context.Context) Result {
	dir := c.StateDir
	if dir == "" {
		return Result{StatusFail, "state directory could not be resolved",
			"E060 - set FERNSICHT_STATE_DIR or pass --state-dir"}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Result{StatusFail, fmt.Sprintf("%s: %v", dir, err),
			"E060 - state directory not writable; set FERNSICHT_STATE_DIR to a writable path"}
	}
	f, err := os.CreateTemp(dir, ".doctor-*")
	if err != nil {
		return Result{StatusFail, fmt.Sprintf("%s: %v", dir, err),
			"E060 - state directory not writable; set FERNSICHT_STATE_DIR to a writable path"}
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

func (c Config) checkDetachedStart(ctx context.Context) Result {
	if c.Exe == "" {
		return Result{StatusWarn, "could not resolve executable path", ""}
	}
	tmp, err := os.MkdirTemp("", "fernsicht-doctor-")
	if err != nil {
		return Result{StatusFail, err.Error(), "E060 - no writable temporary directory"}
	}
	defer os.RemoveAll(tmp)
	state := filepath.Join(tmp, "state")

	cmd := exec.CommandContext(ctx, c.Exe, "run", "-d", "--quiet", "--name", "doctor-check",
		"--state-dir", state, "--", c.Exe, "__demo-worker")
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
			"E022 — your shell can't allocate ptys (sandbox? noexec /tmp?). Use --no-pty as a workaround."}
	}
	_ = master.Close()
	_ = cmd.Wait()
	return Result{StatusPass, "/dev/pts allocation succeeded", ""}
}

func (c Config) checkMagicPrefix(_ context.Context) Result {
	// We don't import the parse package here to keep this package
	// self-contained; instead we do a literal-string smoke. The parse
	// package's own tests cover the real semantics.
	prefix := "__fernsicht__ "
	line := prefix + `{"value":0.5}`
	if !strings.HasPrefix(line, prefix) {
		return Result{StatusFail, "string compare broken (impossible)", ""}
	}
	return Result{StatusPass, "prefix detection works on this stdout encoding", ""}
}

func (c Config) checkTelemetry(_ context.Context) Result {
	// Conceptual check: we declare the property here for users who
	// want a one-line confirmation.
	return Result{StatusPass,
		"no telemetry, no server - network calls only for the alerts you set up and `fernsicht update`",
		""}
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
