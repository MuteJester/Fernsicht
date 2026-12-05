package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/card"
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

// lsCommand handles `fernsicht ls [--all] [--json] [--brief [--mark-seen]]`.
func lsCommand(args []string) int {
	fs := flag.NewFlagSet("ls", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	all := fs.Bool("all", false, "Show every job.")
	asJSON := fs.Bool("json", false, "Print assessed records as JSON.")
	brief := fs.Bool("brief", false, "One line per running or not-yet-seen job; nothing when there is nothing to report.")
	markSeen := fs.Bool("mark-seen", false, "With --brief: mark the finished jobs it printed as seen.")
	cwd := fs.String("cwd", "", "With --brief: list only jobs started in DIR or below; count the rest.")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagError("ls", fs, err)
	}
	if len(pos) > 0 {
		return usageError("ls", errors.New("unexpected argument "+pos[0]))
	}
	if (*markSeen || *cwd != "") && !*brief {
		return usageError("ls", errors.New("--mark-seen and --cwd need --brief"))
	}
	if *brief {
		if *asJSON || *all {
			return usageError("ls", errors.New("--brief does not combine with --json or --all"))
		}
		lsBrief(*stateDir, *config, *cwd, *markSeen, os.Stdout)
		return 0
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
		state := lsStateWord(rec)
		if r.new {
			state += " (unseen)"
		}
		progress, eta := "-", "-"
		if p := rec.Progress; p != nil {
			progress = job.ProgressText(p, rec.State)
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

// statusCommand handles `fernsicht status <job> [--json]`.
func statusCommand(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	stateDir := fs.String("state-dir", "", "Job state directory.")
	config := fs.String("config", "", "Explicit .fernsicht.toml path.")
	asJSON := fs.Bool("json", false, "Print the assessed record as JSON.")
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagError("status", fs, err)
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
		printDigestWithGoal(os.Stdout, h.Store, rec)
	}
	if rec.State.Terminal() {
		_ = h.MarkSeen(rec.ID)
	}
	return 0
}

// printWaitDigest is the digest with the card's when-done line on its
// first line: the next step, for whoever waited.
func printWaitDigest(w io.Writer, st *job.Store, rec job.Record) {
	d := job.Digest(rec, localHost(), time.Now())
	if c, err := card.Read(st.JobDir(rec.ID)); err == nil && c.WhenDone != "" {
		first, rest, _ := strings.Cut(d, "\n")
		d = first + " · when done: " + c.WhenDone
		if rest != "" {
			d += "\n" + rest
		}
	}
	fmt.Fprintln(w, d)
}

// printDigestWithGoal is the digest with the card's goal as its second
// line, when the job has one.
func printDigestWithGoal(w io.Writer, st *job.Store, rec job.Record) {
	d := job.Digest(rec, localHost(), time.Now())
	if c, err := card.Read(st.JobDir(rec.ID)); err == nil && c.Goal != "" {
		first, rest, _ := strings.Cut(d, "\n")
		d = first + "\ngoal: " + c.Goal
		if rest != "" {
			d += "\n" + rest
		}
	}
	fmt.Fprintln(w, d)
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
	asJSON := fs.Bool("json", false, `Print {"job":N,"lines":[{"line":N,"text":...}]} (with --errors: "errors").`)
	pos, err := parseInterspersed(fs, args)
	if err != nil {
		return flagError("logs", fs, err)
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
	if *errs && *asJSON {
		type errLine struct {
			Line int64  `json:"line"`
			Text string `json:"text"`
		}
		out := struct {
			Job    int       `json:"job"`
			Errors []errLine `json:"errors"`
		}{Job: rec.ID, Errors: []errLine{}}
		for _, e := range rec.Errors {
			if re == nil || re.MatchString(e.Text) {
				out.Errors = append(out.Errors, errLine{e.Line, e.Text})
			}
		}
		b, _ := json.Marshal(out)
		fmt.Println(string(b))
		return 0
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
	if *asJSON {
		fmt.Println(string(logsJSON(rec.ID, lines)))
		return 0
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

// logsJSON is `logs --json`: numbered lines, and {"omitted":N} where
// the log cap dropped N lines.
func logsJSON(id int, lines []job.LogLine) []byte {
	type entry struct {
		Line    int64   `json:"line,omitempty"`
		Text    *string `json:"text,omitempty"`
		Omitted int     `json:"omitted,omitempty"`
	}
	out := struct {
		Job   int     `json:"job"`
		Lines []entry `json:"lines"`
	}{Job: id, Lines: []entry{}}
	for _, l := range lines {
		if l.No == 0 {
			var n int
			if _, err := fmt.Sscanf(l.Text, "[fernsicht: %d lines omitted]", &n); err == nil {
				out.Lines = append(out.Lines, entry{Omitted: n})
				continue
			}
		}
		text := l.Text
		out.Lines = append(out.Lines, entry{Line: l.No, Text: &text})
	}
	b, _ := json.Marshal(out)
	return b
}

// briefLimit caps `ls --brief` so a session-start hook on a busy shared
// state dir cannot flood an agent's context.
const briefLimit = 10

// lsBrief prints one line per running job and per finished job nobody has
// seen yet, and nothing at all when there is nothing to report. It never
// fails: it runs from session-start hooks, where an error would only add
// noise, so a missing or unusable state dir prints nothing.
//
// With scope set, only jobs started in that directory or below are listed
// (and marked seen); the others are counted on one line, so a session in
// one project does not consume another project's news.
func lsBrief(stateDir, config, scope string, markSeen bool, w io.Writer) {
	c, err := loadConfig(config)
	if err != nil {
		return
	}
	// A session-start hook runs this everywhere: never create a store.
	st, err := openExistingStore(stateDir, c)
	if err != nil {
		return
	}
	h := &jobStoreHandle{st}
	recs, err := h.List()
	if err != nil {
		return
	}
	now := time.Now()
	inScope := dirMatcher(scope)
	var rows []job.Record
	elsewhere := 0
	for _, r := range recs {
		a := h.WithMarkers(job.Assess(*r, now, job.LocalProbe()))
		if a.State.Terminal() && a.Seen {
			continue
		}
		if !inScope(a.Cwd) {
			elsewhere++
			continue
		}
		rows = append(rows, a)
	}
	// Running jobs first, then the newest outcomes: old unseen failures
	// must not push current work past the cap.
	sort.Slice(rows, func(i, j int) bool {
		ti, tj := rows[i].State.Terminal(), rows[j].State.Terminal()
		if ti != tj {
			return !ti
		}
		return rows[i].ID > rows[j].ID
	})
	for i, rec := range rows {
		if i == briefLimit {
			fmt.Fprintf(w, "… and %d more (fernsicht ls)\n", len(rows)-briefLimit)
			break
		}
		line := briefLine(rec, now)
		if !rec.State.Terminal() {
			if c, err := card.Read(h.JobDir(rec.ID)); err == nil && c.Goal != "" {
				line += " · goal: " + c.Goal
			}
		}
		fmt.Fprintln(w, line)
		// Mark only outcomes the supervisor recorded. A job that merely
		// looks lost may still be running; the recorder clears the mark
		// anyway when it writes the end.
		if markSeen && rec.State.Terminal() {
			_ = h.MarkSeen(rec.ID)
		}
	}
	if elsewhere > 0 {
		fmt.Fprintf(w, "… and %d more in other directories (fernsicht ls)\n", elsewhere)
	}
}

// dirMatcher reports whether a job's working directory is dir or below
// it. An empty dir matches everything. Symlinks are resolved on both
// sides, best effort.
func dirMatcher(dir string) func(string) bool {
	if dir == "" {
		return func(string) bool { return true }
	}
	canon := func(p string) string {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		return filepath.Clean(p)
	}
	root := canon(dir)
	cache := map[string]bool{}
	return func(cwd string) bool {
		if cwd == "" {
			return false
		}
		if v, ok := cache[cwd]; ok {
			return v
		}
		c := canon(cwd)
		v := c == root || strings.HasPrefix(c, strings.TrimSuffix(root, string(filepath.Separator))+string(filepath.Separator))
		cache[cwd] = v
		return v
	}
}

// lsStateWord is the STATE column of `ls`.
func lsStateWord(rec job.Record) string {
	switch {
	case rec.State == job.StateRunning && rec.Stalled:
		return "stalled"
	case rec.State == job.StateRunning && rec.BusySilent:
		return "busy, silent"
	}
	return string(rec.State)
}

// briefLine renders one `ls --brief` line, e.g.
// `job 7 "align" FAILED 40m ago (unseen)` or
// `job 9 "train" running 12m · 82%`.
func briefLine(rec job.Record, now time.Time) string {
	name := rec.DisplayName()
	if r := []rune(name); len(r) > 40 {
		name = string(r[:39]) + "…"
	}
	var word string
	switch {
	case rec.State == job.StateRunning && rec.Stalled:
		word = "STALLED"
	case rec.State == job.StateRunning && rec.BusySilent:
		word = "BUSY, SILENT"
	case rec.State == job.StateFailed:
		word = "FAILED"
	case rec.State == job.StateLost:
		word = "LOST"
	default:
		word = string(rec.State)
	}
	line := fmt.Sprintf("job %d %q %s ", rec.ID, name, word)
	if rec.State.Terminal() {
		end := rec.StartedAt
		switch {
		case rec.EndedAt != nil:
			end = *rec.EndedAt
		case rec.State == job.StateLost:
			// No end was recorded: the supervisor was last heard then.
			end = rec.HeartbeatAt
		}
		line += job.FormatDuration(now.Sub(end)) + " ago"
	} else {
		line += job.FormatDuration(now.Sub(rec.StartedAt))
	}
	if p := rec.Progress; p != nil {
		line += " · " + job.ProgressText(p, rec.State)
	}
	if rec.State.Terminal() {
		line += " (unseen)"
	}
	return line
}
