package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/doctor"
	"github.com/MuteJester/fernsicht/cli/internal/job"
	"golang.org/x/term"
)

// doctorCommand handles `fernsicht doctor [--state-dir DIR] [--config PATH]`:
// it runs the checks and prints one PASS/WARN/FAIL line each, in colour
// on a terminal unless NO_COLOR is set. Exits 0 on PASS/WARN, 1 on FAIL.
func doctorCommand(args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory to check.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(os.Stdout, "doctor", fs)
			return 0
		}
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return 2
	}

	var confDir string
	c, err := loadConfig(*config)
	if err == nil && c != nil {
		confDir = c.Jobs.StateDir
	}
	dir, _ := job.ResolveStateDir(*stateDir, confDir)
	cfg := doctor.Config{StateDir: dir}
	if err == nil {
		cfg.Notify, _ = notifySection(*config, c)
	}
	checks := doctor.DefaultChecks(cfg)

	useColor := doctorColor(runtime.GOOS, os.Getenv("NO_COLOR"), term.IsTerminal(int(os.Stdout.Fd())))
	r := &doctor.Runner{Out: os.Stdout, NoColor: !useColor}

	fmt.Println("Fernsicht doctor — running diagnostics...")
	fmt.Println()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	worst := r.Run(ctx, checks)

	fmt.Println()
	switch worst {
	case doctor.StatusPass:
		fmt.Println("All checks passed. fernsicht is ready to run jobs.")
		return 0
	case doctor.StatusWarn:
		fmt.Println("All required checks passed; some warnings — see above.")
		return 0
	default:
		fmt.Println("One or more checks failed. Address the FAIL items + hints above.")
		return 1
	}
}

// doctorColor reports whether doctor colours its output: on a Unix
// terminal, unless NO_COLOR is set. Windows consoles without VT
// processing would print the escape codes, so Windows gets none.
func doctorColor(goos, noColor string, isTerm bool) bool {
	return goos != "windows" && noColor == "" && isTerm
}
