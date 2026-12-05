// Command check runs every test fernsicht has and writes one report:
// formatting, vet on each release platform, unit tests (with the race
// detector and coverage), the end-to-end suites, the journeys, the
// feature catalog, the installer and Python tests, and optionally the
// fuzzers. Run it before a release:
//
//	cd cli && go run ./test/check            # about 3 minutes
//	cd cli && go run ./test/check -fuzz 30s  # plus 30s per fuzzer
//
// The report is a Markdown file (test/reports/latest.md by default);
// the exit code is 0 only when every stage passed.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

type stage struct {
	Name     string
	Result   string // pass, fail, skip
	Note     string
	Duration time.Duration
	Packages []*pkg
	Output   string // for non-test stages: what failed
}

type pkg struct {
	Name     string
	Pass     int
	Fail     int
	Skip     int
	Elapsed  float64
	Coverage string
	Failed   bool
	Output   []string // package-level output (panics in init, build errors)
	Tests    map[string]*test
}

type test struct {
	Name    string
	Action  string
	Elapsed float64
	Output  []string
}

type event struct {
	Action     string
	Package    string
	ImportPath string // build-output / build-fail events (Go 1.24+)
	Test       string
	Elapsed    float64
	Output     string
}

var (
	cliRoot  string
	repoRoot string
	coverRE  = regexp.MustCompile(`coverage: ([0-9.]+%) of statements`)
)

func main() {
	out := flag.String("out", "", "report path (default test/reports/latest.md)")
	fuzz := flag.Duration("fuzz", 0, "run each fuzzer for this long (0: seeds only)")
	race := flag.Bool("race", true, "unit tests with the race detector")
	cover := flag.Bool("cover", true, "measure coverage of unit and end-to-end tests together")
	allowSkipFlag := flag.Bool("allow-skip", false, "a skipped stage (no pytest, say) does not fail the check")
	only := flag.String("only", "", "comma-separated stages to run: format,vet,unit,e2e,scenarios,catalog,python,fuzz")
	flag.Parse()

	wd, _ := os.Getwd()
	cliRoot = findCLIRoot(wd)
	repoRoot = filepath.Dir(cliRoot)
	if *out == "" {
		*out = filepath.Join(cliRoot, "test", "reports", "latest.md")
	}
	allowSkip := *allowSkipFlag
	known := map[string]bool{"format": true, "vet": true, "unit": true, "e2e": true, "scenarios": true, "catalog": true, "python": true, "fuzz": true}
	if *only != "" {
		for _, st := range strings.Split(*only, ",") {
			if !known[strings.TrimSpace(st)] {
				fmt.Fprintf(os.Stderr, "check: unknown stage %q (stages: format, vet, unit, e2e, scenarios, catalog, python, fuzz)\n", st)
				os.Exit(2)
			}
		}
	}
	want := func(s string) bool { return *only == "" || strings.Contains(","+*only+",", ","+s+",") }
	// The race detector needs cgo; the Makefile turns cgo off for
	// release builds.
	raceNote := ""
	if *race {
		if out, _ := command(cliRoot, nil, "go", "env", "CGO_ENABLED"); strings.TrimSpace(out) != "1" {
			*race = false
			raceNote = "race detector off: cgo is disabled (CGO_ENABLED=1 turns it on)"
		}
	}

	start := time.Now()
	var stages []*stage
	run := func(name string, f func() *stage) {
		if !want(name) {
			return
		}
		fmt.Printf("▶ %-10s ", name)
		t0 := time.Now()
		s := f()
		s.Name, s.Duration = name, time.Since(t0)
		fmt.Printf("%-4s %6s  %s\n", strings.ToUpper(s.Result), s.Duration.Round(time.Second), s.Note)
		stages = append(stages, s)
	}

	run("format", formatStage)
	run("vet", vetStage)
	// Coverage data from unit tests and from every run of the binary
	// in the end-to-end tests goes to one directory, so the report
	// shows what all tests together exercise.
	var coverDir string
	var e2eEnv []string
	if *cover {
		coverDir, _ = os.MkdirTemp("", "fernsicht-cover-")
		defer os.RemoveAll(coverDir)
		e2eEnv = []string{"FERNSICHT_E2E_COVERDIR=" + coverDir}
	}
	unitArgs := []string{"-cover", "-covermode=atomic"}
	if *race {
		unitArgs = append(unitArgs, "-race")
	}
	unitArgs = append(unitArgs, "./internal/...", "./cmd/...")
	if coverDir != "" {
		unitArgs = append(unitArgs, "-args", "-test.gocoverdir="+coverDir)
	}
	run("unit", func() *stage {
		s := goTest(unitArgs, nil)
		if raceNote != "" {
			s.Note += "; " + raceNote
		}
		return s
	})
	run("e2e", func() *stage { return goTest([]string{"-timeout", "15m", "./test/e2e/..."}, e2eEnv) })
	run("scenarios", func() *stage { return goTest([]string{"-timeout", "10m", "./test/scenarios/..."}, e2eEnv) })
	catalogJSON := filepath.Join(os.TempDir(), fmt.Sprintf("fernsicht-catalog-%d.json", os.Getpid()))
	defer os.Remove(catalogJSON)
	run("catalog", func() *stage {
		return goTest([]string{"./test/catalog/..."}, []string{"FERNSICHT_CATALOG_REPORT=" + catalogJSON})
	})
	run("python", pythonStage)
	if *fuzz > 0 {
		run("fuzz", func() *stage { return fuzzStage(*fuzz) })
	}

	report := render(stages, catalogJSON, time.Since(start), *fuzz) + coverage(coverDir)
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	if err := os.WriteFile(*out, []byte(report), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	stamped := filepath.Join(filepath.Dir(*out), time.Now().Format("2006-01-02-150405")+".md")
	_ = os.WriteFile(stamped, []byte(report), 0o644)

	failed, skipped := 0, 0
	for _, s := range stages {
		switch s.Result {
		case "fail":
			failed++
		case "skip":
			skipped++
		}
	}
	fmt.Printf("\nreport: %s\n", *out)
	switch {
	case failed > 0:
		fmt.Printf("FAIL: %d of %d stages failed\n", failed, len(stages))
		os.Exit(1)
	case skipped > 0 && !allowSkip:
		fmt.Printf("INCOMPLETE: %d of %d stages were skipped (see the report; -allow-skip accepts that)\n", skipped, len(stages))
		os.Exit(1)
	case len(stages) == 0:
		fmt.Println("nothing ran")
		os.Exit(2)
	}
	fmt.Printf("PASS: %d stages\n", len(stages))
}

func findCLIRoot(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if b, err := os.ReadFile(filepath.Join(d, "go.mod")); err == nil && strings.Contains(string(b), "fernsicht/cli") {
			return d
		}
		if filepath.Dir(d) == d {
			fmt.Fprintln(os.Stderr, "check: run inside the fernsicht cli module")
			os.Exit(2)
		}
	}
}

func command(dir string, env []string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var b bytes.Buffer
	cmd.Stdout, cmd.Stderr = &b, &b
	err := cmd.Run()
	return b.String(), err
}

func formatStage() *stage {
	out, err := command(cliRoot, nil, "gofmt", "-l", ".")
	if err != nil {
		return &stage{Result: "fail", Note: "gofmt did not run", Output: out}
	}
	if files := strings.TrimSpace(out); files != "" {
		return &stage{Result: "fail", Note: fmt.Sprintf("%d files need gofmt", len(strings.Fields(files))), Output: files}
	}
	return &stage{Result: "pass", Note: "every file is gofmt-clean"}
}

func vetStage() *stage {
	var bad []string
	var outs strings.Builder
	for _, goos := range []string{"linux", "darwin", "windows"} {
		out, err := command(cliRoot, []string{"GOOS=" + goos}, "go", "vet", "./...")
		if err != nil {
			bad = append(bad, goos)
			fmt.Fprintf(&outs, "## %s\n%s\n", goos, out)
		}
	}
	if len(bad) > 0 {
		return &stage{Result: "fail", Note: "vet failed for " + strings.Join(bad, ", "), Output: outs.String()}
	}
	return &stage{Result: "pass", Note: "linux, darwin, windows"}
}

// goTest runs go test -json and folds the events per package.
func goTest(args, env []string) *stage {
	cmd := exec.Command("go", append([]string{"test", "-count=1", "-json"}, args...)...)
	cmd.Dir = cliRoot
	cmd.Env = append(os.Environ(), env...)
	stdout, _ := cmd.StdoutPipe()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return &stage{Result: "fail", Note: err.Error()}
	}
	pkgs := map[string]*pkg{}
	var buildOut strings.Builder
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		var e event
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			buildOut.WriteString(sc.Text() + "\n")
			continue
		}
		if e.Action == "build-output" || e.Action == "build-fail" {
			// Compile errors: keyed by ImportPath ("pkg [pkg.test]").
			buildOut.WriteString(e.Output)
			if e.Action == "build-fail" {
				name, _, _ := strings.Cut(e.ImportPath, " ")
				p := pkgs[name]
				if p == nil {
					p = &pkg{Name: strings.TrimPrefix(name, "github.com/MuteJester/fernsicht/cli/"), Tests: map[string]*test{}}
					pkgs[name] = p
				}
				p.Failed = true
			}
			continue
		}
		p := pkgs[e.Package]
		if p == nil {
			p = &pkg{Name: strings.TrimPrefix(e.Package, "github.com/MuteJester/fernsicht/cli/"), Tests: map[string]*test{}}
			pkgs[e.Package] = p
		}
		if e.Test == "" {
			if m := coverRE.FindStringSubmatch(e.Output); m != nil {
				p.Coverage = m[1]
			}
			switch e.Action {
			case "fail":
				p.Failed, p.Elapsed = true, e.Elapsed
			case "pass", "skip":
				p.Elapsed = e.Elapsed
			case "output":
				p.Output = append(p.Output, e.Output)
			}
			continue
		}
		tt := p.Tests[e.Test]
		if tt == nil {
			tt = &test{Name: e.Test}
			p.Tests[e.Test] = tt
		}
		switch e.Action {
		case "output":
			tt.Output = append(tt.Output, e.Output)
		case "pass", "fail", "skip":
			tt.Action, tt.Elapsed = e.Action, e.Elapsed
		}
	}
	err := cmd.Wait()
	s := &stage{Result: "pass"}
	total, failed, skipped, badPkgs := 0, 0, 0, 0
	for _, p := range pkgs {
		for name, tt := range p.Tests {
			if strings.Contains(name, "/") {
				continue // subtests count with their parent
			}
			switch tt.Action {
			case "pass":
				p.Pass++
			case "fail":
				p.Fail++
			case "skip":
				p.Skip++
			}
		}
		total += p.Pass + p.Fail + p.Skip
		failed += p.Fail
		skipped += p.Skip
		if p.Failed || p.Fail > 0 {
			s.Result = "fail"
		}
		if p.Failed && p.Fail == 0 {
			badPkgs++ // failed without a failing test: build error, panic, TestMain
		}
		s.Packages = append(s.Packages, p)
	}
	sort.Slice(s.Packages, func(i, j int) bool { return s.Packages[i].Name < s.Packages[j].Name })
	if err != nil {
		s.Result = "fail"
	}
	if b := strings.TrimSpace(buildOut.String() + stderr.String()); b != "" && s.Result == "fail" {
		s.Output = b
	}
	s.Note = fmt.Sprintf("%d tests in %d packages: %d failed, %d skipped", total, len(pkgs), failed, skipped)
	if badPkgs > 0 {
		s.Note += fmt.Sprintf(", %d packages failed outside a test", badPkgs)
	}
	if err != nil && failed == 0 && badPkgs == 0 {
		s.Note += " (go test failed: see Failures)"
	}
	return s
}

func pythonStage() *stage {
	py := "python3"
	if runtime.GOOS == "windows" {
		py = "python"
	}
	if _, err := command(repoRoot, nil, py, "-m", "pytest", "--version"); err != nil {
		return &stage{Result: "skip", Note: "pytest is not installed (pip install pytest)"}
	}
	// As CI runs them: the installer tests from the repository root,
	// the SDK tests from their package with its sources on the path.
	sdk := filepath.Join(repoRoot, "publishers", "python")
	runs := []struct {
		name, dir string
		env, args []string
	}{
		{"installers", repoRoot, nil, []string{"cli/test/install"}},
		{"python sdk", sdk, []string{"PYTHONPATH=" + filepath.Join(sdk, "src")}, []string{"tests"}},
	}
	s := &stage{Result: "pass"}
	var notes, outs []string
	for _, r := range runs {
		out, err := command(r.dir, r.env, py, append([]string{"-m", "pytest", "-q", "-p", "no:cacheprovider"}, r.args...)...)
		lines := strings.Split(strings.TrimSpace(out), "\n")
		notes = append(notes, r.name+": "+lines[len(lines)-1])
		if err != nil {
			s.Result = "fail"
			outs = append(outs, "## "+r.name+"\n"+out)
		}
	}
	s.Note, s.Output = strings.Join(notes, "; "), strings.Join(outs, "\n")
	return s
}

var fuzzFunc = regexp.MustCompile(`(?m)^func (Fuzz[A-Za-z0-9_]+)\(`)

func fuzzStage(d time.Duration) *stage {
	var targets [][2]string
	_ = filepath.WalkDir(filepath.Join(cliRoot, "internal"), func(p string, de os.DirEntry, err error) error {
		if err != nil || de.IsDir() || !strings.HasSuffix(p, "_test.go") {
			return err
		}
		b, _ := os.ReadFile(p)
		for _, m := range fuzzFunc.FindAllStringSubmatch(string(b), -1) {
			rel, _ := filepath.Rel(cliRoot, filepath.Dir(p))
			targets = append(targets, [2]string{"./" + filepath.ToSlash(rel), m[1]})
		}
		return nil
	})
	s := &stage{Result: "pass"}
	var notes, outs []string
	for _, tg := range targets {
		out, err := command(cliRoot, nil, "go", "test", tg[0], "-run", "^$", "-fuzz", "^"+tg[1]+"$", "-fuzztime", d.String())
		if err != nil {
			s.Result = "fail"
			notes = append(notes, tg[1]+" FAILED")
			outs = append(outs, "## "+tg[1]+"\n"+out)
		} else {
			notes = append(notes, tg[1])
		}
	}
	s.Note = fmt.Sprintf("%d fuzzers × %s: %s", len(targets), d, strings.Join(notes, ", "))
	s.Output = strings.Join(outs, "\n")
	return s
}

type catalogRow struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Evidence []string `json:"evidence"`
	Untested string   `json:"untested"`
}

func render(stages []*stage, catalogJSON string, total, fuzz time.Duration) string {
	var b strings.Builder
	w := func(format string, a ...any) { fmt.Fprintf(&b, format, a...) }

	verdict := "PASS"
	for _, s := range stages {
		if s.Result == "fail" {
			verdict = "FAIL"
		}
	}
	commit, _ := command(repoRoot, nil, "git", "rev-parse", "--short", "HEAD")
	branch, _ := command(repoRoot, nil, "git", "rev-parse", "--abbrev-ref", "HEAD")
	dirty, _ := command(repoRoot, nil, "git", "status", "--porcelain", "--untracked-files=no")
	goVer, _ := command(cliRoot, nil, "go", "env", "GOVERSION")
	state := "clean"
	if strings.TrimSpace(dirty) != "" {
		state = "uncommitted changes"
	}

	w("# fernsicht check: %s\n\n", verdict)
	w("| | |\n|---|---|\n")
	w("| When | %s |\n", time.Now().Format("2006-01-02 15:04 MST"))
	w("| Commit | %s on %s (%s) |\n", strings.TrimSpace(commit), strings.TrimSpace(branch), state)
	w("| Platform | %s/%s, %s |\n", runtime.GOOS, runtime.GOARCH, strings.TrimSpace(goVer))
	w("| Took | %s |\n\n", total.Round(time.Second))

	w("## Stages\n\n| Stage | Result | Time | Detail |\n|---|---|---|---|\n")
	for _, s := range stages {
		w("| %s | %s | %s | %s |\n", s.Name, mark(s.Result), s.Duration.Round(time.Second), s.Note)
	}
	if fuzz == 0 {
		w("\nFuzzers ran on their seed inputs only (inside `unit`); `-fuzz 30s` explores further.\n")
	}

	// Failures first: what to fix.
	var fails []string
	for _, s := range stages {
		if s.Result == "fail" && s.Output != "" {
			fails = append(fails, fmt.Sprintf("### %s\n\n```\n%s\n```\n", s.Name, clip(s.Output, 60)))
		}
		for _, p := range s.Packages {
			if p.Failed && p.Fail == 0 {
				fails = append(fails, fmt.Sprintf("### %s: package failed outside a test\n\n```\n%s\n```\n", p.Name, clip(strings.Join(p.Output, ""), 40)))
			}
			for _, tt := range sortedTests(p) {
				if tt.Action == "fail" && !strings.Contains(tt.Name, "/") {
					fails = append(fails, fmt.Sprintf("### %s: %s\n\n```\n%s\n```\n", p.Name, tt.Name, clip(strings.Join(tt.Output, ""), 40)))
				}
			}
		}
	}
	if len(fails) > 0 {
		w("\n## Failures\n\n%s", strings.Join(fails, "\n"))
	}

	w("\n## Suites\n\n| Stage | Package | Passed | Failed | Skipped | Time | Coverage |\n|---|---|---|---|---|---|---|\n")
	var all []*test
	skips := map[string][]string{}
	for _, s := range stages {
		for _, p := range s.Packages {
			if p.Pass+p.Fail+p.Skip == 0 && !p.Failed {
				continue
			}
			cov := p.Coverage
			if cov == "" {
				cov = "–"
			}
			w("| %s | %s | %d | %d | %d | %.1fs | %s |\n", s.Name, p.Name, p.Pass, p.Fail, p.Skip, p.Elapsed, cov)
			for _, tt := range p.Tests {
				if strings.Contains(tt.Name, "/") {
					continue
				}
				all = append(all, &test{Name: p.Name + ": " + tt.Name, Elapsed: tt.Elapsed})
				if tt.Action == "skip" {
					skips[skipReason(tt.Output)] = append(skips[skipReason(tt.Output)], tt.Name)
				}
			}
		}
	}

	if len(skips) > 0 {
		w("\n## Skipped here\n\nTests that need another platform or tool; CI runs them where they apply.\n\n")
		var reasons []string
		for r := range skips {
			reasons = append(reasons, r)
		}
		sort.Strings(reasons)
		for _, r := range reasons {
			w("- %s: %d (%s)\n", r, len(skips[r]), strings.Join(first(skips[r], 6), ", "))
		}
	}

	sort.Slice(all, func(i, j int) bool { return all[i].Elapsed > all[j].Elapsed })
	w("\n## Slowest tests\n\n")
	for _, tt := range first2(all, 10) {
		w("- %.1fs %s\n", tt.Elapsed, tt.Name)
	}

	renderCatalog(&b, catalogJSON)
	return b.String()
}

func renderCatalog(b *strings.Builder, path string) {
	w := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	data, err := os.ReadFile(path)
	var rows []catalogRow
	if err != nil || json.Unmarshal(data, &rows) != nil {
		w("\n## Feature catalog\n\nNo catalog data: the catalog stage did not run or failed before writing it.\n")
		return
	}
	w("\n## Feature catalog\n\nThe user-facing surface, read from the program, and whether a test uses each item.\n\n")
	w("| Kind | Items | With a test | Known gaps |\n|---|---|---|---|\n")
	type count struct{ n, tested, gaps int }
	byKind := map[string]*count{}
	var kinds, gaps []string
	for _, r := range rows {
		c := byKind[r.Kind]
		if c == nil {
			c = &count{}
			byKind[r.Kind] = c
			kinds = append(kinds, r.Kind)
		}
		c.n++
		if len(r.Evidence) > 0 {
			c.tested++
		}
		if r.Untested != "" {
			c.gaps++
			gaps = append(gaps, fmt.Sprintf("- `%s`: %s", r.ID, r.Untested))
		}
	}
	sort.Strings(kinds)
	for _, k := range kinds {
		c := byKind[k]
		w("| %s | %d | %d | %d |\n", k, c.n, c.tested, c.gaps)
	}
	if len(gaps) > 0 {
		w("\nKnown gaps (test/catalog/untested.txt):\n\n%s\n", strings.Join(gaps, "\n"))
	}
	beh, err := os.ReadFile(filepath.Join(cliRoot, "test", "catalog", "behaviors.md"))
	if err != nil {
		return
	}
	var manual []string
	n := 0
	for _, line := range strings.Split(string(beh), "\n") {
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		n++
		if i := strings.Index(line, " — UNTESTED"); i > 0 {
			manual = append(manual, fmt.Sprintf("- [ ] %s%s", line[2:i], strings.TrimPrefix(line[i:], " — UNTESTED")))
		}
	}
	w("\n%d documented behaviors are mapped to their tests in test/catalog/behaviors.md; %d have no automatic test.\n", n, len(manual))
	if len(manual) > 0 {
		w("\n## Check by hand before a release\n\n%s\n", strings.Join(manual, "\n"))
	}
}

var covLine = regexp.MustCompile(`(?m)^\s*github\.com/MuteJester/fernsicht/cli/(\S+)\s+coverage: ([0-9.]+)% of statements`)

// coverage renders the combined coverage of unit and end-to-end tests.
func coverage(dir string) string {
	if dir == "" {
		return ""
	}
	out, err := command(cliRoot, nil, "go", "tool", "covdata", "percent", "-i", dir)
	if err != nil {
		return "\n## Coverage\n\nNot measured: " + strings.TrimSpace(out) + "\n"
	}
	var b strings.Builder
	b.WriteString("\n## Coverage: unit and end-to-end tests together\n\n")
	b.WriteString("Statements run by any test, including every command the end-to-end tests ran through the binary.\n\n| Package | Coverage |\n|---|---|\n")
	for _, m := range covLine.FindAllStringSubmatch(out, -1) {
		if strings.HasPrefix(m[1], "test/") {
			continue
		}
		fmt.Fprintf(&b, "| %s | %s%% |\n", m[1], m[2])
	}
	prof := filepath.Join(dir, "profile.txt")
	if _, err := command(cliRoot, nil, "go", "tool", "covdata", "textfmt", "-i", dir, "-o", prof); err == nil {
		if f, err := command(cliRoot, nil, "go", "tool", "cover", "-func", prof); err == nil {
			lines := strings.Split(strings.TrimSpace(f), "\n")
			total := strings.Fields(lines[len(lines)-1])
			fmt.Fprintf(&b, "| **all** | **%s** |\n", total[len(total)-1])
		}
	}
	return b.String()
}

func mark(r string) string {
	switch r {
	case "pass":
		return "✅ pass"
	case "fail":
		return "❌ FAIL"
	}
	return "⏭ skip"
}

func sortedTests(p *pkg) []*test {
	var ts []*test
	for _, t := range p.Tests {
		ts = append(ts, t)
	}
	sort.Slice(ts, func(i, j int) bool { return ts[i].Name < ts[j].Name })
	return ts
}

var skipLine = regexp.MustCompile(`_test\.go:\d+: (.+)`)

func skipReason(out []string) string {
	for _, l := range out {
		if m := skipLine.FindStringSubmatch(l); m != nil {
			return strings.TrimSpace(m[1])
		}
	}
	return "skipped"
}

func clip(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = append([]string{fmt.Sprintf("... %d lines above ...", len(lines)-n)}, lines[len(lines)-n:]...)
	}
	return strings.Join(lines, "\n")
}

func first(s []string, n int) []string {
	if len(s) > n {
		return append(s[:n:n], "...")
	}
	return s
}

func first2(s []*test, n int) []*test {
	if len(s) > n {
		return s[:n]
	}
	return s
}
