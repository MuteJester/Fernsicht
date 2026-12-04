package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/MuteJester/fernsicht/cli/internal/agents"
)

// agentsCommand handles `fernsicht agents snippet|install [--file PATH]`.
func agentsCommand(args []string) int {
	if len(args) == 0 {
		return usageError("agents", errors.New("want a subcommand: snippet or install"))
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Println(usageLines["agents"])
		fmt.Println("\n  snippet   Print the instructions block for AGENTS.md (or GEMINI.md, CLAUDE.md, ...).")
		fmt.Println("  install   Add or update that block in ./AGENTS.md, or in --file PATH.")
		return 0
	case "snippet":
		if len(args) > 1 {
			return usageError("agents", errors.New("snippet takes no arguments"))
		}
		fmt.Print(agents.Snippet())
		return 0
	case "install":
		fs := flag.NewFlagSet("agents install", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		file := fs.String("file", "AGENTS.md", "File to add the instructions to.")
		pos, err := parseInterspersed(fs, args[1:])
		if err != nil {
			return usageError("agents", err)
		}
		if len(pos) > 0 {
			return usageError("agents", errors.New("unexpected argument "+pos[0]))
		}
		res, err := agents.Install(*file)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[fernsicht] error: agents install: %v\n", err)
			return 1
		}
		switch res {
		case agents.Added:
			fmt.Printf("added the fernsicht block to %s\n", *file)
		case agents.Replaced:
			fmt.Printf("replaced the fernsicht block in %s (edits inside the markers are not kept)\n", *file)
		default:
			fmt.Printf("%s already up to date\n", *file)
		}
		return 0
	default:
		return usageError("agents", fmt.Errorf("unknown subcommand %q (want snippet or install)", args[0]))
	}
}
