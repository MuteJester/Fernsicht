// Command fernsicht wraps any shell command and records it as a local
// job whose progress, output and outcome can be checked later.
//
// Subcommand surface (one file per command in this package, mostly):
//
//	run         — run a command as a recorded job, -d to detach (run.go)
//	ls, status, logs — read jobs (jobs.go)
//	wait        — block until a job ends, stalls or matches (wait.go)
//	watch       — follow a job live (watch.go)
//	stop        — stop a running job (stop.go)
//	rm          — delete jobs, stopping a running one first (rm.go)
//	card, note  — a job's card and notes (card.go)
//	follow, unfollow — one message per follower (follow.go)
//	agents      — teach coding agents to use fernsicht (agents.go)
//	notify      — set up and test alerts (notify.go)
//	mcp         — serve the job commands over MCP (mcp.go)
//	__supervise — hidden: the detached supervisor of `run -d` (supervise.go)
//	demo        — one-minute demo job, watched in-process (demo.go)
//	doctor      — check that fernsicht works here (doctor.go)
//	completion  — generate shell completion scripts (completion.go)
//	update      — check for a newer version (update.go)
//	version     — print version + build info (this file)
package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"time"
)

// version is overridden at link time via -ldflags="-X main.version=...".
var version = "0.0.0-dev"

// commit is the git short-sha, set via -ldflags at release time.
var commit = "dev"

// buildDate is the build timestamp, set via -ldflags at release time.
var buildDate = "unknown"

func init() {
	bi, ok := debug.ReadBuildInfo()
	version, commit, buildDate = buildVersion(version, commit, buildDate, bi, ok)
}

// buildVersion fills in what -ldflags did not set from the Go build
// info: the module version of a `go install ...@ref` build, and the git
// revision and time of any build from a checkout. Release builds (set
// by -ldflags) are kept as they are.
func buildVersion(v, c, d string, bi *debug.BuildInfo, ok bool) (string, string, string) {
	if !ok || bi == nil {
		return v, c, d
	}
	if v == "0.0.0-dev" {
		if mv := bi.Main.Version; mv != "" && mv != "(devel)" {
			v = strings.TrimPrefix(mv, "v")
		}
	}
	var rev, at string
	dirty := false
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.time":
			at = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if rev == "" && at == "" {
		// A module-cache build (go install ...@main) has no vcs
		// settings; its pseudo-version holds the time and commit.
		rev, at = pseudoVersionParts(bi.Main.Version)
	}
	if c == "dev" && rev != "" {
		if len(rev) > 7 {
			rev = rev[:7]
		}
		if dirty {
			rev += "-dirty"
		}
		c = rev
	}
	if d == "unknown" && at != "" {
		d = at
	}
	return v, c, d
}

// pseudoVersionParts reads the commit and its time from a Go
// pseudo-version such as v0.1.3-0.20261205101500-a1c9e2f3b4d5.
func pseudoVersionParts(v string) (rev, at string) {
	i := strings.LastIndexByte(v, '-')
	if i < 0 {
		return "", ""
	}
	rev, rest := v[i+1:], v[:i]
	j := strings.LastIndexAny(rest, "-.")
	if len(rev) != 12 || j < 0 || len(rest)-j-1 != 14 {
		return "", ""
	}
	ts, err := time.Parse("20060102150405", rest[j+1:])
	if err != nil {
		return "", ""
	}
	return rev, ts.UTC().Format(time.RFC3339)
}

func main() {
	if len(os.Args) < 2 {
		printHelp(os.Stdout)
		os.Exit(0)
	}

	cmd := os.Args[1]
	switch cmd {
	case "--version", "-V", "version":
		printVersion(os.Stdout)
	case "--help", "-h", "help":
		printHelp(os.Stdout)
	case "run":
		os.Exit(runCommand(os.Args[2:]))
	case "wait":
		os.Exit(waitCommand(os.Args[2:]))
	case "watch":
		os.Exit(watchCommand(os.Args[2:]))
	case "stop":
		os.Exit(stopCommand(os.Args[2:]))
	case "rm":
		os.Exit(rmCommand(os.Args[2:]))
	case "card":
		os.Exit(cardCommand(os.Args[2:]))
	case "note":
		os.Exit(noteCommand(os.Args[2:]))
	case "follow":
		os.Exit(followCommand(os.Args[2:]))
	case "unfollow":
		os.Exit(unfollowCommand(os.Args[2:]))
	case "ls":
		os.Exit(lsCommand(os.Args[2:]))
	case "status":
		os.Exit(statusCommand(os.Args[2:]))
	case "logs":
		os.Exit(logsCommand(os.Args[2:]))
	case "agents":
		os.Exit(agentsCommand(os.Args[2:]))
	case "notify":
		os.Exit(notifyCommand(os.Args[2:]))
	case "mcp":
		os.Exit(mcpCommand(os.Args[2:]))
	case "__supervise":
		os.Exit(superviseCommand(os.Args[2:]))
	case "demo":
		os.Exit(demoCommand(os.Args[2:]))
	case "__demo-worker":
		runDemoWorker()
	case "doctor":
		os.Exit(doctorCommand(os.Args[2:]))
	case "completion":
		os.Exit(completionCommand(os.Args[2:]))
	case "update":
		os.Exit(updateCommand(os.Args[2:]))
	default:
		fmt.Fprintf(os.Stderr, "fernsicht: unknown command %q\n", cmd)
		// Suggest closest match — most "unknown" cases are typos.
		if suggestion := suggestCommand(cmd); suggestion != "" {
			fmt.Fprintf(os.Stderr, "  did you mean: fernsicht %s?\n", suggestion)
		}
		fmt.Fprintln(os.Stderr, "Run `fernsicht --help` for the full list.")
		os.Exit(2)
	}
}

// suggestCommand picks the most-similar known subcommand to user
// input. Tiny Levenshtein-style scorer — no external deps.
func suggestCommand(typed string) string {
	candidates := []string{
		"run", "stop", "rm", "wait", "watch", "ls", "status", "logs", "card", "note", "follow", "unfollow", "agents", "notify", "mcp",
		"demo", "doctor", "completion", "update", "version", "help",
	}
	best := ""
	bestScore := -1
	for _, c := range candidates {
		score := commonPrefixLen(typed, c)
		// Bonus if same length (likely a typo, not a different word).
		if len(typed) == len(c) {
			score += 2
		}
		if score > bestScore && score >= 2 {
			bestScore = score
			best = c
		}
	}
	return best
}

func commonPrefixLen(a, b string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

func printVersion(w io.Writer) {
	fmt.Fprintf(w, "fernsicht %s\n", version)
	fmt.Fprintf(w, "  commit:   %s\n", commit)
	fmt.Fprintf(w, "  built:    %s\n", buildDate)
	fmt.Fprintf(w, "  go:       %s\n", runtime.Version())
	fmt.Fprintf(w, "  os/arch:  %s/%s\n", runtime.GOOS, runtime.GOARCH)
}

// printHelp renders the top-level help.
func printHelp(w io.Writer) {
	fmt.Fprint(w, `fernsicht — run commands as jobs you can check on later.

USAGE
    fernsicht <command> [flags]
    fernsicht run [-d] [--name NAME] -- <wrapped command> [args...]

COMMANDS
    run         Run a command as a recorded job (-d: detach and return).
    ls          List jobs (AGE is the time since the job started).
    status      Show a job's digest.
    wait        Block until a job ends, stalls or matches; print one digest.
    watch       Follow a job live: one line per milestone.
    logs        Show a job's output.
    stop        Stop a running job (--reason: say why, on its card).
    rm          Delete jobs now; a running one is stopped first.
    card        Show a job's card: who started it, why, what is expected, notes.
    note        Leave a short signed note on a job's card.
    follow      Get one message when a job ends or reaches a point.
    unfollow    Stop following a job.
    agents      Teach coding agents to use fernsicht (writes AGENTS.md).
    notify      Set up and test alerts: phone (ntfy), desktop, webhook, command.
    mcp         Serve the job commands over MCP (stdio) for clients without a shell.
    demo        Run a one-minute demo job and watch it.
    doctor      Check that fernsicht works on this machine.
    completion  Generate shell completion scripts.
    update      Check for a newer version and show how to upgrade.
    version     Print version + build info.

EXAMPLES
    # Start a long job in the background:
    fernsicht run -d --name train -- python train.py

    # Block until it ends; the exit code says how it went:
    fernsicht wait train

    # See every job:
    fernsicht ls

    # Tell coding agents in this project to use it:
    fernsicht agents install

    # Get a phone alert when a job fails, stalls or finishes:
    fernsicht notify setup

    # Try it without writing anything first:
    fernsicht demo

    # Tab completion for your shell (one-time):
    fernsicht completion bash > /etc/bash_completion.d/fernsicht

LEARN MORE
    fernsicht <command> --help   per-command reference
    https://github.com/MuteJester/Fernsicht

    Job state is local files; nothing leaves your machine except the alerts you set up.
`)
}
