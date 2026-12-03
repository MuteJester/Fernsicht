package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// recentWindow is how long ended jobs stay in the default `ls`.
const recentWindow = 24 * time.Hour

// parseInterspersed parses flags that may come before or after the
// positional arguments.
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return pos, nil
		}
		pos = append(pos, fs.Arg(0))
		rest = fs.Args()[1:]
	}
}

// openForRead loads config and opens the store; on failure it prints
// the error and returns exit code 64.
func openForRead(stateDir, config string) (*jobStoreHandle, int) {
	c, err := loadConfig(config)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: config load: %v\n", err)
		return nil, 64
	}
	st, err := openStore(stateDir, c)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: %v\n", err)
		return nil, 64
	}
	return &jobStoreHandle{st}, 0
}

type jobStoreHandle struct{ *job.Store }

// resolveJob finds the job for ref and returns its assessed record.
func resolveJob(h *jobStoreHandle, ref string) (job.Record, bool) {
	rec, err := h.Resolve(ref)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: no job %q\n", ref)
		return job.Record{}, false
	}
	return readerView(h.Store, *rec), true
}

// lsCommand handles `fernsicht ls [--all] [--json]`.
func lsCommand(args []string) int {
	fs := flag.NewFlagSet("ls", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	all := fs.Bool("all", false, "Show every job.")
	asJSON := fs.Bool("json", false, "Print assessed records as JSON.")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return lsUsage(err)
	}
	if len(pos) > 0 {
		return lsUsage(errors.New("unexpected argument " + pos[0]))
	}
	h, code := openForRead(*stateDir, *config)
	if h == nil {
		return code
	}
	recs, err := h.List()
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: list jobs: %v\n", err)
		return 1
	}
	now := time.Now()
	type row struct {
		rec job.Record
		new bool
	}
	var rows []row
	for _, r := range recs {
		a := h.WithMarkers(job.Assess(*r, now, job.LocalProbe()))
		unseen := a.State.Terminal() && !a.Seen
		if !*all && a.State.Terminal() && !unseen {
			if a.EndedAt != nil && now.Sub(*a.EndedAt) > recentWindow {
				continue
			}
		}
		rows = append(rows, row{a, unseen})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].rec.ID < rows[j].rec.ID })

	if *asJSON {
		out := make([]job.Record, 0, len(rows))
		for _, r := range rows {
			out = append(out, r.rec)
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	if len(rows) == 0 {
		fmt.Println("no jobs")
		return 0
	}
	local := localHost()
	remote := false
	for _, r := range rows {
		if r.rec.Host != "" && r.rec.Host != local {
			remote = true
		}
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	hdr := "ID\tNAME\tSTATE\tPROGRESS\tETA\tAGE"
	if remote {
		hdr += "\tHOST"
	}
	fmt.Fprintln(tw, hdr)
	for _, r := range rows {
		rec := r.rec
		state := string(rec.State)
		if rec.State == job.StateRunning && rec.Stalled {
			state = "stalled"
		}
		if r.new {
			state += " (new)"
		}
		progress, eta := "-", "-"
		if p := rec.Progress; p != nil {
			progress = fmt.Sprintf("%d%%", int(p.Fraction*100+0.5))
			if !rec.State.Terminal() && p.EtaSec != nil {
				eta = job.FormatDuration(time.Duration(*p.EtaSec * float64(time.Second)))
			}
		}
		name := rec.DisplayName()
		if name == "" {
			name = "-"
		}
		if r := []rune(name); len(r) > 28 {
			name = string(r[:27]) + "…"
		}
		age := job.FormatDuration(now.Sub(rec.StartedAt))
		line := fmt.Sprintf("%d\t%s\t%s\t%s\t%s\t%s", rec.ID, name, state, progress, eta, age)
		if remote {
			host := rec.Host
			if host == "" {
				host = local
			}
			line += "\t" + host
		}
		fmt.Fprintln(tw, line)
	}
	tw.Flush()
	return 0
}

func lsUsage(err error) int {
	fmt.Fprintf(os.Stderr, "[fernsicht] error: ls: %v\n", err)
	fmt.Fprintln(os.Stderr, "Usage: fernsicht ls [--all] [--json] [--state-dir DIR]")
	return 64
}

// statusCommand handles `fernsicht status <job> [--json]`.
func statusCommand(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	asJSON := fs.Bool("json", false, "Print the assessed record as JSON.")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return usageError("status", err)
	}
	if len(pos) != 1 {
		return usageError("status", errors.New("want exactly one job (ID, name or last)"))
	}
	h, code := openForRead(*stateDir, *config)
	if h == nil {
		return code
	}
	rec, ok := resolveJob(h, pos[0])
	if !ok {
		return 64
	}
	if *asJSON {
		b, _ := json.MarshalIndent(rec, "", "  ")
		fmt.Println(string(b))
	} else {
		printDigest(os.Stdout, rec)
	}
	if rec.State.Terminal() {
		_ = h.MarkSeen(rec.ID)
	}
	return 0
}

// logsCommand handles `fernsicht logs <job> [--tail N] [--errors] [--grep RE] [--all]`.
func logsCommand(args []string) int {
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	tail := fs.Int("tail", 50, "Show the last N lines.")
	errs := fs.Bool("errors", false, "Show spotted error lines.")
	grep := fs.String("grep", "", "Only lines matching this regular expression.")
	all := fs.Bool("all", false, "Show the whole log.")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return usageError("logs", err)
	}
	if len(pos) != 1 {
		return usageError("logs", errors.New("want exactly one job (ID, name or last)"))
	}
	var re *regexp.Regexp
	if *grep != "" {
		if re, err = regexp.Compile(*grep); err != nil {
			fmt.Fprintf(os.Stderr, "[fernsicht] error: logs: invalid --grep: %v\n", err)
			return 64
		}
	}
	h, code := openForRead(*stateDir, *config)
	if h == nil {
		return code
	}
	rec, ok := resolveJob(h, pos[0])
	if !ok {
		return 64
	}
	if *errs {
		for _, e := range rec.Errors {
			if re == nil || re.MatchString(e.Text) {
				fmt.Printf("%d: %s\n", e.Line, e.Text)
			}
		}
		return 0
	}
	n := *tail
	if *all {
		n = 0
	}
	lines, err := job.ReadLog(h.JobDir(rec.ID), n, re)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[fernsicht] error: read log: %v\n", err)
		return 1
	}
	var sb strings.Builder
	for _, l := range lines {
		if l.No == 0 {
			sb.WriteString(l.Text + "\n")
		} else {
			fmt.Fprintf(&sb, "%d: %s\n", l.No, l.Text)
		}
	}
	fmt.Print(sb.String())
	return 0
}
