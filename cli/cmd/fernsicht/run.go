package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/cfg"
	"github.com/MuteJester/fernsicht/cli/internal/job"
	"github.com/MuteJester/fernsicht/cli/internal/notify"
	"github.com/MuteJester/fernsicht/cli/internal/output"
	"github.com/MuteJester/fernsicht/cli/internal/parse"
	"github.com/MuteJester/fernsicht/cli/internal/supervisor"
	"github.com/MuteJester/fernsicht/cli/internal/wrap"
)

const (
	detachStartupWait = 5 * time.Second
	detachPollEvery   = 100 * time.Millisecond
	// detachMinWindow: a command that ends this soon after `run -d`
	// is reported with its final digest rather than as "started".
	detachMinWindow = 500 * time.Millisecond
)

// removedRunFlags were parsed by 0.1 for the signaling server. They are
// still accepted, with a warning, so old scripts keep working.
var removedRunFlags = map[string]bool{
	"server-url": true, "join-secret": true, "max-viewers": true,
	"share": true, "qr": true, "no-qr": true, "copy-url": true,
	"url-file": true, "no-fail-on-bridge": true,
}

// runCommand handles `fernsicht run [flags] -- <command> [args...]`:
// it runs the command as a recorded job, in the foreground or (-d)
// under a detached supervisor.
func runCommand(args []string) int {
	s, code, ok := prepareRun("run", args)
	if !ok {
		return code
	}
	if s.flags.detach {
		return runDetached(s)
	}
	return runForeground(s)
}

// runFlags is the parsed flag bundle shared by `run` and `__supervise`.
type runFlags struct {
	noPty       bool
	noUnbuffer  bool
	debug       bool
	noDetect    bool
	noMagic     bool
	strictMagic bool
	label       string
	quiet       bool
	digest      bool
	unit        string
	patterns    stringSlice // repeated --pattern
	strict      bool
	outputMode  string
	config      string
	webhook     string
	notify      bool
	noNotify    bool
	onEnd       string

	detach        bool
	name          string
	stateDir      string
	stallAfter    string
	errorPatterns stringSlice // repeated --error-pattern

	jobID int // __supervise only
}

// stringSlice satisfies flag.Value so --pattern can repeat.
type stringSlice []string

func (s *stringSlice) String() string     { return strings.Join(*s, "; ") }
func (s *stringSlice) Set(v string) error { *s = append(*s, v); return nil }

func newRunFlagSet(name string, f *runFlags) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	fs.BoolVar(&f.noPty, "no-pty", false, "Don't allocate a pty.")
	fs.BoolVar(&f.noUnbuffer, "no-unbuffer", false, "Don't set PYTHONUNBUFFERED=1 etc.")
	fs.BoolVar(&f.debug, "debug", false, "Verbose internal logging.")
	fs.BoolVar(&f.noDetect, "no-detect", false, "Disable Tier-1 auto-detection.")
	fs.BoolVar(&f.noMagic, "no-magic", false, "Don't intercept __fernsicht__ prefix lines.")
	fs.BoolVar(&f.strictMagic, "strict-magic", false, "Exit 250 on invalid magic-prefix lines.")
	fs.StringVar(&f.label, "label", "", "Job label (default: the command).")
	fs.BoolVar(&f.quiet, "quiet", false, "Suppress fernsicht's own output.")
	fs.BoolVar(&f.digest, "digest", false, "Send the command's output only to the job log and print the job digest when it ends.")
	fs.StringVar(&f.unit, "unit", "", "Progress unit (default: it).")
	fs.Var(&f.patterns, "pattern", "Custom progress regex (repeatable); see: fernsicht magic.")
	fs.BoolVar(&f.strict, "strict", false, "Exit 255 instead of running unrecorded when the job cannot be recorded.")
	fs.StringVar(&f.outputMode, "output", "text", "Output mode: text|json.")
	fs.StringVar(&f.config, "config", "", "Explicit .fernsicht.toml path.")
	fs.StringVar(&f.webhook, "webhook", "", "POST the final job record as JSON to URL when the job ends.")
	fs.BoolVar(&f.notify, "notify", false, "Alert through the configured channels when this job ends, however short it was.")
	fs.BoolVar(&f.noNotify, "no-notify", false, "No configured alerts for this job (--webhook and --on-end still fire).")
	fs.StringVar(&f.onEnd, "on-end", "", "Run this shell command when the job ends (job details in FERNSICHT_* variables).")

	fs.BoolVar(&f.detach, "d", false, "Run detached; print the job ID and return.")
	fs.BoolVar(&f.detach, "detach", false, "Run detached; print the job ID and return.")
	fs.StringVar(&f.name, "name", "", "Job name, usable instead of the ID.")
	fs.StringVar(&f.stateDir, "state-dir", "", "Job state directory.")
	fs.StringVar(&f.stallAfter, "stall-after", "", "Stall window floor (default from config, else 10m).")
	fs.Var(&f.errorPatterns, "error-pattern", "Extra error-line regex (repeatable).")

	var ignored string
	for name := range removedRunFlags {
		switch name {
		case "server-url", "join-secret", "max-viewers", "url-file":
			fs.StringVar(&ignored, name, "", removedFlagUsage)
		default:
			fs.BoolVar(new(bool), name, false, removedFlagUsage)
		}
	}
	return fs
}

// runSetup is everything `run` and `__supervise` resolve before
// starting the command.
type runSetup struct {
	fs            *flag.FlagSet
	flags         runFlags
	cmdArgs       []string
	outMode       output.Mode
	config        *cfg.File
	customParsers []parse.Parser
	errorPatterns []*regexp.Regexp
	stallAfter    time.Duration
	logCap        int64
	retention     time.Duration
	alerts        *notify.Plan
}

// prepareRun parses flags and config. On failure it has already
// printed the error and returns (nil, code, false).
func prepareRun(name string, args []string) (*runSetup, int, bool) {
	// --help before the `--` (or with no `--` at all) is ours; after
	// it, it belongs to the wrapped command.
	if before, _, _ := splitAtSeparator(args); name == "run" {
		for _, a := range before {
			if isHelpFlag(a) {
				var f runFlags
				printUsage(os.Stdout, "run", newRunFlagSet(name, &f))
				return nil, 0, false
			}
		}
	}
	flagArgs, cmdArgs, ok := splitAtSeparator(args)
	if !ok {
		printRunMissingSeparator(args, os.Stderr)
		return nil, 2, false
	}
	if len(cmdArgs) == 0 {
		fmt.Fprintln(os.Stderr,
			"[fernsicht] error: no command after `--`. Usage: fernsicht run [flags] -- <command> [args...]")
		return nil, 2, false
	}

	s := &runSetup{cmdArgs: cmdArgs}
	s.fs = newRunFlagSet(name, &s.flags)
	if name == "__supervise" {
		s.fs.IntVar(&s.flags.jobID, "job", 0, "Job ID to supervise.")
	}
	if err := s.fs.Parse(flagArgs); err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		fmt.Fprintln(os.Stderr, "Run `fernsicht run --help` for the supported flags.")
		return nil, 2, false
	}
	if s.fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: unexpected argument %q before `--`\n", s.fs.Arg(0))
		return nil, 2, false
	}
	s.fs.Visit(func(fl *flag.Flag) {
		if removedRunFlags[fl.Name] {
			fmt.Fprintf(os.Stderr,
				"[fernsicht] warn: --%s was removed in 1.0 (Fernsicht no longer uses a server); ignoring.\n", fl.Name)
		}
	})

	fail := func(format string, a ...any) (*runSetup, int, bool) {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: "+format+"\n", a...)
		return nil, 2, false
	}

	var err error
	if s.outMode, err = output.ParseMode(s.flags.outputMode); err != nil {
		return fail("%v", err)
	}
	if s.flags.digest && s.flags.detach {
		return fail("--digest and -d are exclusive (wait on a detached job with `fernsicht wait`)")
	}
	if s.flags.digest && s.outMode == output.ModeJSON {
		return fail("--digest and --output json are exclusive")
	}
	if s.flags.name != "" {
		if err := job.ValidateName(s.flags.name); err != nil {
			return fail("%v", err)
		}
	}

	// Load .fernsicht.toml (if any). Missing config is fine; only
	// PARSE errors (or a missing explicit --config) abort.
	if s.config, err = loadConfig(s.flags.config); err != nil {
		return fail("config load: %v", err)
	}
	mergeConfigDefaults(&s.flags, s.config)

	if s.customParsers, err = compileCustomPatterns(s.flags.patterns, s.config); err != nil {
		return fail("%v", err)
	}

	pats := append([]string(nil), s.flags.errorPatterns...)
	if s.config != nil {
		pats = append(pats, s.config.Jobs.ErrorPatterns...)
	}
	for _, p := range pats {
		re, err := regexp.Compile(p)
		if err != nil {
			return fail("invalid error pattern %q: %v", p, err)
		}
		s.errorPatterns = append(s.errorPatterns, re)
	}

	stall := s.flags.stallAfter
	if stall == "" && s.config != nil {
		stall = s.config.Jobs.StallAfter
	}
	s.stallAfter = defaultStallAfter
	if stall != "" {
		d, err := time.ParseDuration(stall)
		if err != nil || d <= 0 {
			return fail("invalid stall-after %q (want a positive duration like 10m)", stall)
		}
		s.stallAfter = d
	}

	s.logCap = job.DefaultLogCap
	if s.config != nil && s.config.Jobs.LogCapMB > 0 {
		s.logCap = int64(s.config.Jobs.LogCapMB) << 20
	}
	s.retention = retention(s.config)

	nc, err := notifySection(s.flags.config, s.config)
	if err != nil {
		return fail("config load: %v", err)
	}
	chans, on, minDur, err := notify.PlanFromConfig(nc)
	if err != nil {
		return fail("%v", err)
	}
	s.alerts = &notify.Plan{
		Configured: chans, On: on, MinDuration: minDur,
		Force: s.flags.notify, Silence: s.flags.noNotify, ErrLog: os.Stderr,
	}
	if s.flags.webhook != "" {
		s.alerts.Explicit = append(s.alerts.Explicit, notify.Webhook(s.flags.webhook))
	}
	if s.flags.onEnd != "" {
		s.alerts.Explicit = append(s.alerts.Explicit, notify.Command(s.flags.onEnd))
	}
	return s, 0, true
}

// mergeConfigDefaults overlays config-file defaults onto unset flag
// values. Flag > env > config > default.
func mergeConfigDefaults(f *runFlags, c *cfg.File) {
	if c == nil {
		return
	}
	if f.unit == "" {
		f.unit = c.Run.DefaultUnit
	}
	if !f.strict {
		f.strict = c.Run.Strict
	}
}

// wrapOptions builds the wrap options for the command (terminal stdio).
func (s *runSetup) wrapOptions() wrap.Options {
	return wrap.Options{
		Command:       s.cmdArgs[0],
		Args:          s.cmdArgs[1:],
		NoPty:         s.flags.noPty,
		NoUnbuffer:    s.flags.noUnbuffer,
		Debug:         s.flags.debug,
		NoDetect:      s.flags.noDetect,
		NoMagic:       s.flags.noMagic,
		StrictMagic:   s.flags.strictMagic,
		CustomParsers: s.customParsers,
	}
}

// newRecord is the initial (starting) record of a job.
func (s *runSetup) newRecord(supervisorPID int) *job.Record {
	cwd, _ := os.Getwd()
	now := time.Now()
	return &job.Record{
		Name:           s.flags.name,
		Label:          defaultLabel(s.flags.label, s.cmdArgs),
		Command:        append([]string(nil), s.cmdArgs...),
		Cwd:            cwd,
		Host:           localHost(),
		SupervisorPID:  supervisorPID,
		State:          job.StateStarting,
		StallWindowSec: s.stallAfter.Seconds(),
		StartedAt:      now,
		HeartbeatAt:    now,
	}
}

// supervisorOptions builds the supervisor options for rec.
func (s *runSetup) supervisorOptions(st *job.Store, rec *job.Record, w wrap.Options) supervisor.Options {
	return supervisor.Options{
		Store:         st,
		Record:        rec,
		Wrap:          w,
		StallAfter:    s.stallAfter,
		ErrorPatterns: s.errorPatterns,
		LogCap:        s.logCap,
		ErrLog:        os.Stderr,
		Alerts:        s.alerts,
	}
}

// runForeground supervises the command in this process, with the
// terminal as its stdio.
func runForeground(s *runSetup) int {
	emitter := output.NewEmitter(nil)
	if s.outMode == output.ModeJSON {
		emitter = output.NewEmitter(os.Stdout)
	}
	w := s.wrapOptions()
	if s.outMode == output.ModeJSON {
		w.OnTick = func(t parse.Tick) { emitter.Tick(t.TaskID, t.Value, t.N, t.Total) }
	}

	st, err := openStore(s.flags.stateDir, s.config)
	var rec *job.Record
	if err == nil {
		_, _ = st.Prune(s.retention, time.Now())
		rec = s.newRecord(os.Getpid())
		err = st.Create(rec)
	}
	if err != nil {
		return runUnrecorded(s, w, err)
	}
	if !s.flags.quiet && !s.flags.digest {
		fmt.Fprintf(os.Stderr, "[fernsicht] job %d · status: fernsicht status %d\n", rec.ID, rec.ID)
	}
	emitter.JobStart(rec.ID, rec.Name, st.JobDir(rec.ID))

	sw := w
	if s.flags.digest {
		// The output goes to the job log only; the digest replaces it.
		// A pty keeps tools printing progress as they would on a terminal.
		sw.Stdout, sw.Stderr = io.Discard, io.Discard
		if !s.flags.noPty && runtime.GOOS != "windows" {
			sw.ForcePty, sw.PtyCols, sw.PtyRows = true, 200, 50
		}
	}
	final, res, err := supervisor.Run(context.Background(), s.supervisorOptions(st, rec, sw))
	if errors.Is(err, supervisor.ErrRecorder) {
		return runUnrecorded(s, w, err)
	}
	code := mirrorExit(res, err)
	emitter.JobEnd(final.ID, string(final.State), code, final.ElapsedSec)
	if s.flags.digest {
		shown := final
		if cur, err := st.Read(final.ID); err == nil {
			shown = readerView(st, *cur)
		}
		printDigest(os.Stdout, shown)
		_ = st.MarkSeen(shown.ID)
	}
	return code
}

// runUnrecorded handles a job store that cannot be used: with --strict
// it exits 255, otherwise the command runs anyway (fail-open).
func runUnrecorded(s *runSetup, w wrap.Options, cause error) int {
	if s.flags.digest {
		// Running anyway would stream the whole output --digest exists
		// to keep out of the caller's context.
		fmt.Fprintf(os.Stderr, "[fernsicht] error: job recording unavailable (%v); --digest needs a recorded job, rerun without it\n", cause)
		return 255
	}
	if s.flags.strict {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: job recording unavailable: %v\n", cause)
		return 255
	}
	fmt.Fprintf(os.Stderr,
		"[fernsicht] warn: job recording unavailable (%v); running the command unrecorded.\n", cause)
	res, err := wrap.Run(context.Background(), w)
	return mirrorExit(res, err)
}

// mirrorExit is run's exit code: the command's own (128+N for signal
// N), 250 for strict-magic, 254 when it could not be spawned.
func mirrorExit(res wrap.Result, err error) int {
	code := res.ExitCode
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		if code == 0 {
			code = 254
		}
	}
	return code
}

// runDetached creates the job, starts a detached supervisor for it and
// reports once the command is running (or has already ended).
func runDetached(s *runSetup) int {
	st, err := openStore(s.flags.stateDir, s.config)
	var rec *job.Record
	if err == nil {
		_, _ = st.Prune(s.retention, time.Now())
		rec = s.newRecord(0)
		err = st.Create(rec)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: job recording unavailable: %v\n", err)
		return 255
	}

	exe, err := os.Executable()
	if err == nil {
		logPath := filepath.Join(st.JobDir(rec.ID), "supervisor.log")
		_, err = supervisor.SpawnDetached(exe, superviseArgs(s, rec.ID, st.Dir), logPath)
	}
	if err != nil {
		now := time.Now()
		rec.State, rec.EndedAt = job.StateFailed, &now
		rec.Exit = &job.Exit{Code: 254}
		rec.Error = "could not start supervisor: " + err.Error()
		_ = st.Write(rec)
		fmt.Fprintf(os.Stderr, "[fernsicht] error: could not start supervisor: %v\n", err)
		return 254
	}

	spawned := time.Now()
	for {
		cur, err := st.Read(rec.ID)
		if err == nil {
			a := readerView(st, *cur)
			if a.State.Terminal() {
				printEnded(s, a, st)
				_ = st.MarkSeen(a.ID)
				return terminalExitCode(a)
			}
			if a.State == job.StateRunning && time.Since(spawned) >= detachMinWindow {
				printStarted(s, a, st)
				return 0
			}
		}
		if time.Since(spawned) >= detachStartupWait {
			shown := *rec
			if err == nil {
				shown = *cur
			}
			printStarted(s, shown, st)
			fmt.Fprintln(os.Stderr, "[fernsicht] warn: supervisor has not reported yet")
			return 0
		}
		time.Sleep(detachPollEvery)
	}
}

// superviseArgs is the hidden __supervise command line: the original
// run flags minus -d/--detach (and the removed, ignored ones), with the
// job ID and resolved state dir.
func superviseArgs(s *runSetup, id int, stateDir string) []string {
	args := []string{"__supervise", "--job", strconv.Itoa(id), "--state-dir", stateDir}
	s.fs.Visit(func(fl *flag.Flag) {
		switch {
		case fl.Name == "d" || fl.Name == "detach" || fl.Name == "state-dir" || removedRunFlags[fl.Name]:
		case fl.Name == "pattern":
			for _, p := range s.flags.patterns {
				args = append(args, "--pattern="+p)
			}
		case fl.Name == "error-pattern":
			for _, p := range s.flags.errorPatterns {
				args = append(args, "--error-pattern="+p)
			}
		default:
			args = append(args, "--"+fl.Name+"="+fl.Value.String())
		}
	})
	args = append(args, "--")
	return append(args, s.cmdArgs...)
}

func printStarted(s *runSetup, rec job.Record, st *job.Store) {
	if s.outMode == output.ModeJSON {
		output.NewEmitter(os.Stdout).JobStarted(rec.ID, rec.Name, st.JobDir(rec.ID))
		return
	}
	fmt.Printf("job %d started · %q\n", rec.ID, rec.DisplayName())
	fmt.Printf("  status: fernsicht status %d\n", rec.ID)
	fmt.Printf("  wait:   fernsicht wait %d\n", rec.ID)
}

// printEnded reports a job that ended inside the startup window: its
// digest, or in JSON mode one job_end line shaped like job_started.
func printEnded(s *runSetup, rec job.Record, st *job.Store) {
	if s.outMode != output.ModeJSON {
		printDigest(os.Stdout, rec)
		return
	}
	code := terminalExitCode(rec)
	if rec.Exit != nil {
		code = rec.Exit.Code
	}
	output.NewEmitter(os.Stdout).JobEnded(rec.ID, rec.Name, st.JobDir(rec.ID), string(rec.State), code, rec.ElapsedSec)
}

// compileCustomPatterns folds --pattern flag values + config-file
// patterns into a slice of compiled parse.Parser. Errors out at
// startup so users see typos immediately.
func compileCustomPatterns(flagPatterns []string, configFile *cfg.File) ([]parse.Parser, error) {
	var out []parse.Parser

	// --pattern (anonymous regex from CLI). Auto-name them
	// "flag-1", "flag-2" so users can identify them in --debug logs.
	for i, regex := range flagPatterns {
		cp := parse.CustomPattern{
			Name:         fmt.Sprintf("flag-%d", i+1),
			Regex:        regex,
			ValueCapture: 1, // assume the FIRST capture is the value (most common)
		}
		p, err := cp.Compile()
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}

	if configFile != nil {
		for _, e := range configFile.Detection.Patterns {
			cp := parse.CustomPattern{
				Name:         e.Name,
				Regex:        e.Regex,
				ValueCapture: e.ValueCapture,
				NCapture:     e.NCapture,
				TotalCapture: e.TotalCapture,
			}
			p, err := cp.Compile()
			if err != nil {
				return nil, err
			}
			out = append(out, p)
		}
	}
	return out, nil
}

// defaultLabel computes the job label when the user didn't pass one.
func defaultLabel(explicit string, cmdArgs []string) string {
	if explicit != "" {
		return explicit
	}
	// Collapse whitespace runs (including newlines from a multi-line
	// `python -c` script) so the label is one line.
	// A path argument (a script, a binary) shows as its base name; an
	// argument with whitespace (a -c script) is kept as it is.
	short := make([]string, len(cmdArgs))
	for i, a := range cmdArgs {
		short[i] = a
		if strings.ContainsAny(a, `/\`) && !strings.ContainsAny(a, " \t\n") {
			if b := filepath.Base(a); b != "." && b != string(filepath.Separator) {
				short[i] = b
			}
		}
	}
	full := strings.Join(strings.Fields(strings.Join(short, " ")), " ")
	if r := []rune(full); len(r) > 60 {
		return string(r[:57]) + "..."
	}
	return full
}

// --- separator parsing helpers ---------------------------------------

func splitAtSeparator(args []string) (before, after []string, found bool) {
	for i, a := range args {
		if a == "--" {
			return args[:i], args[i+1:], true
		}
	}
	return args, nil, false
}

func printRunMissingSeparator(args []string, w io.Writer) {
	if len(args) == 0 {
		fmt.Fprintln(w,
			"[fernsicht] error: missing wrapped command.")
		fmt.Fprintln(w,
			"Usage: fernsicht run [flags] -- <command> [args...]")
		return
	}
	if !strings.HasPrefix(args[0], "-") {
		fmt.Fprintln(w,
			"[fernsicht] error: missing `--` separator before the wrapped command.")
		fmt.Fprintln(w,
			"            Did you mean: fernsicht run -- "+strings.Join(args, " "))
		fmt.Fprintln(w,
			"            (use `--` to separate fernsicht flags from the wrapped command)")
		return
	}
	fmt.Fprintln(w,
		"[fernsicht] error: missing `--` separator before the wrapped command.")
	fmt.Fprintln(w,
		"Usage: fernsicht run [flags] -- <command> [args...]")
}
