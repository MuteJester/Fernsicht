// Command fernsicht wraps any shell command and records it as a local
// job whose progress, output and outcome can be checked later.
//
// Subcommand surface (one file per command in this package):
//
//	run         — run a command as a recorded job, -d to detach (run.go)
//	stop        — stop a running job (stop.go)
//	__supervise — hidden: the detached supervisor of `run -d` (supervise.go)
//	demo        — try live progress for one minute (demo.go)
//	url         — removed in 0.2 (this file)
//	doctor      — diagnose installation / network (doctor.go)
//	magic       — magic-prefix protocol reference (magic.go)
//	completion  — generate shell completion scripts (completion.go)
//	update      — check for / install a newer version (update.go)
//	version     — print version + build info (this file)
package main

import (
	"fmt"
	"io"
	"os"
	"runtime"
)

// version is overridden at link time via -ldflags="-X main.version=...".
var version = "0.0.0-dev"

// commit is the git short-sha, set via -ldflags at release time.
var commit = "dev"

// buildDate is the build timestamp, set via -ldflags at release time.
var buildDate = "unknown"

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
	case "ls":
		os.Exit(lsCommand(os.Args[2:]))
	case "status":
		os.Exit(statusCommand(os.Args[2:]))
	case "logs":
		os.Exit(logsCommand(os.Args[2:]))
	case "__supervise":
		os.Exit(superviseCommand(os.Args[2:]))
	case "demo":
		os.Exit(demoCommand(os.Args[2:]))
	case "__demo-worker":
		runDemoWorker()
	case "url":
		fmt.Fprintln(os.Stderr, "fernsicht url was removed in 0.2; use: fernsicht ls")
		os.Exit(2)
	case "doctor":
		os.Exit(doctorCommand(os.Args[2:]))
	case "magic":
		os.Exit(magicCommand(os.Args[2:]))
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
		"run", "stop", "wait", "watch", "ls", "status", "logs", "demo", "doctor", "magic",
		"completion", "update", "version", "help",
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

// printHelp renders the top-level help. Layout matches CLI plan §4.5.
func printHelp(w io.Writer) {
	fmt.Fprint(w, `fernsicht — run commands as jobs you can check on later.

USAGE
    fernsicht <command> [flags]
    fernsicht run -- <wrapped command> [args...]

COMMANDS
    run         Run a command as a recorded job (-d: detach and return).
    stop        Stop a running job.
    wait        Block until a job ends, stalls or matches; print one digest.
    watch       Follow a job live: one line per milestone (for humans).
    ls          List jobs.
    status      Show a job's digest.
    logs        Show a job's output.
    demo        Try a one-minute live progress demo.
    url         Removed in 0.2.
    doctor      Check that fernsicht can reach the signaling server.
    magic       Show the magic-prefix protocol reference.
    completion  Generate shell completion scripts.
    update      Check for or install a newer version.
    version     Print version + build info.

EXAMPLES
    # Try the viewer on your phone:
    fernsicht demo

    # Wrap a Python script:
    fernsicht run -- python train.py

    # Start a job in the background, then stop it:
    fernsicht run -d --name train -- python train.py
    fernsicht stop train

    # Check that fernsicht is working:
    fernsicht doctor

    # Tab completion for your shell (one-time):
    fernsicht completion bash > /etc/bash_completion.d/fernsicht

LEARN MORE
    fernsicht <subcommand> --help   per-subcommand reference
    https://github.com/MuteJester/Fernsicht

    Privacy: no telemetry, no accounts, no server. Jobs are recorded
    as plain files on this machine; nothing leaves it unless you
    pass --webhook.
`)
}
