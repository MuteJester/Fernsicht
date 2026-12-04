package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

const defaultWaitTimeout = 9 * time.Minute

// waitCommand handles
// `fernsicht wait <job...> [--until U] [--timeout 9m] [--any|--all] [--json]`.
// It blocks silently, then prints one digest and exits with a stable code
// (see docs/job-format.md).
func waitCommand(args []string) int {
	fs := flag.NewFlagSet("wait", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	untilStr := fs.String("until", "", "done, stalled, progress:F or match:REGEX.")
	timeout := fs.Duration("timeout", defaultWaitTimeout, "Give up after this long.")
	anyJob := fs.Bool("any", false, "Return when the first job meets the condition (default).")
	allJobs := fs.Bool("all", false, "Return when every job has met the condition.")
	asJSON := fs.Bool("json", false, "Print {\"code\":N,\"jobs\":[...]} as JSON.")

	var refs []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return flagError("wait", fs, err)
		}
		if fs.NArg() == 0 {
			break
		}
		refs = append(refs, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if len(refs) == 0 {
		return usageError("wait", errors.New("want at least one job (ID, name or last)"))
	}
	if *anyJob && *allJobs {
		return usageError("wait", errors.New("--any and --all are exclusive"))
	}
	if *timeout <= 0 {
		return usageError("wait", errors.New("--timeout must be positive"))
	}
	until, err := job.ParseUntil(*untilStr)
	if err != nil {
		return usageError("wait", err)
	}

	c, err := loadConfig(*config)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: config load: %v\n", err)
		return job.ExitUsage
	}
	st, err := openStore(*stateDir, c)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return job.ExitUsage
	}
	var ids []int
	for _, ref := range refs {
		rec, err := st.Resolve(ref)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[fernsicht] error: no job %q\n", ref)
			return job.ExitUsage
		}
		ids = append(ids, rec.ID)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	res, err := job.Wait(ctx, st, ids, until, *allJobs, *timeout, job.LocalProbe())
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return 130
		}
		fmt.Fprintf(os.Stderr, "[fernsicht] error: wait: %v\n", err)
		return job.ExitUsage
	}

	if *asJSON {
		recs := res.Records
		if recs == nil {
			recs = []job.Record{}
		}
		b, _ := json.MarshalIndent(map[string]any{"code": res.Code, "jobs": recs}, "", "  ")
		fmt.Println(string(b))
		return res.Code
	}
	var stalled []string
	for _, r := range res.Records {
		if res.Code == job.ExitTimeout {
			// One line per job: this repeats on every bounded wait.
			head := job.FirstLine(job.Digest(r, localHost(), time.Now()))
			if r.State.Terminal() {
				fmt.Println(head)
			} else {
				fmt.Printf("still running after %s: %s\n", job.FormatTimeout(*timeout), head)
			}
			continue
		}
		printWaitDigest(os.Stdout, st, r)
		if r.Stalled {
			stalled = append(stalled, strconv.Itoa(r.ID))
		}
	}
	if res.Code == job.ExitStalled && until.Kind == job.UntilAttention && len(stalled) > 0 {
		fmt.Printf("hint: fernsicht wait %s --until done keeps waiting through stalls\n", strings.Join(stalled, " "))
	}
	return res.Code
}
