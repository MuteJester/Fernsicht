package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

// usageLines is the one-line synopsis of each job subcommand, shown by
// --help and after a usage error.
var usageLines = map[string]string{
	"run":      "Usage: fernsicht run [flags] -- <command> [args...]",
	"ls":       "Usage: fernsicht ls [--all] [--json] [--brief [--mark-seen] [--cwd DIR]] [--state-dir DIR]",
	"status":   "Usage: fernsicht status <job> [--json] [--state-dir DIR]",
	"logs":     "Usage: fernsicht logs <job> [--tail N] [--errors] [--grep RE] [--all] [--json] [--state-dir DIR]",
	"stop":     "Usage: fernsicht stop <job> [--reason TEXT] [--state-dir DIR]",
	"rm":       "Usage: fernsicht rm <job...> [--state-dir DIR]   (a running job is stopped first)",
	"card":     "Usage: fernsicht card <job> [--json] [--notes] [--goal T] [--expect T] [--when-done T] [--state-dir DIR]",
	"note":     "Usage: fernsicht note <job> <text> [--state-dir DIR]",
	"follow":   "Usage: fernsicht follow <job> [--until done|stalled|progress:F|match:RE] [--codex|--notify|--command CMD] [--timeout 9m] [--json]",
	"unfollow": "Usage: fernsicht unfollow <job> [--state-dir DIR]",
	"wait":     "Usage: fernsicht wait <job...> [--until done|stalled|progress:F|match:RE] [--timeout 9m] [--any|--all] [--json]",
	"watch":    "Usage: fernsicht watch <job> [--every 10] [--json] [--state-dir DIR]",
	"doctor":   "Usage: fernsicht doctor [--state-dir DIR] [--config PATH]",
	"update":   "Usage: fernsicht update [--check]",
	"agents":   "Usage: fernsicht agents snippet | fernsicht agents install [--file AGENTS.md]",
	"mcp":      "Usage: fernsicht mcp   (stdio MCP server; configure it in your MCP client)",
	"notify":   "Usage: fernsicht notify [status] | fernsicht notify setup [--server URL] [--desktop] [--force] | fernsicht notify test   (all take --config PATH)",
}

// usageError prints a usage error for cmd to stderr and returns 64.
func usageError(cmd string, err error) int {
	fmt.Fprintf(os.Stderr, "[fernsicht] error: %s: %v\n", cmd, err)
	fmt.Fprintln(os.Stderr, usageLines[cmd])
	return 64
}

// flagError handles a flag parse error of cmd: -h/--help prints the
// usage to stdout and returns 0; anything else is a usage error (64).
func flagError(cmd string, fs *flag.FlagSet, err error) int {
	if errors.Is(err, flag.ErrHelp) {
		printUsage(os.Stdout, cmd, fs)
		return 0
	}
	return usageError(cmd, err)
}

// printUsage writes cmd's usage line and its flags (flag.PrintDefaults
// format), leaving out hidden ones.
func printUsage(w io.Writer, cmd string, fs *flag.FlagSet) {
	fmt.Fprintln(w, usageLines[cmd])
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Flags:")
	shown := flag.NewFlagSet(fs.Name(), flag.ContinueOnError)
	fs.VisitAll(func(f *flag.Flag) {
		if f.Name == "job" {
			return
		}
		shown.Var(f.Value, f.Name, f.Usage)
		shown.Lookup(f.Name).DefValue = f.DefValue
	})
	shown.SetOutput(w)
	shown.PrintDefaults()
}

// isHelpFlag reports whether arg asks for help.
func isHelpFlag(arg string) bool {
	switch arg {
	case "-h", "--h", "-help", "--help":
		return true
	}
	return false
}
