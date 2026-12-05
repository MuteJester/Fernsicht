package docs

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestDocsHaveNoRemovedSurface(t *testing.T) {
	var pats []*regexp.Regexp
	for _, tok := range RemovedSurface {
		pats = append(pats, regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_-])`+regexp.QuoteMeta(tok)+`($|[^A-Za-z0-9_])`))
	}
	errCode := regexp.MustCompile(`\bE0\d\d\b`)
	for _, f := range UserDocs(t) {
		b, err := os.ReadFile(filepath.Join(RepoRoot, f))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			for j, p := range pats {
				if p.MatchString(line) {
					t.Errorf("%s:%d mentions %q: %s", f, i+1, RemovedSurface[j], strings.TrimSpace(line))
				}
			}
			if m := errCode.FindString(line); m != "" {
				t.Errorf("%s:%d cites error code %s", f, i+1, m)
			}
		}
	}
}

// Every flag `fernsicht run --help` prints is documented in cli.md.
func TestCLIDocsListEveryRunFlag(t *testing.T) {
	out, _, code := Run(t, "run", "--help")
	if code != 0 {
		t.Fatalf("run --help exit %d", code)
	}
	doc, err := os.ReadFile(filepath.Join(RepoRoot, "cli", "docs", "cli.md"))
	if err != nil {
		t.Fatal(err)
	}
	flagLine := regexp.MustCompile(`(?m)^\s+-([a-z][a-z-]*)`)
	for _, m := range flagLine.FindAllStringSubmatch(out, -1) {
		name := m[1]
		want := "`--" + name
		if len(name) == 1 {
			want = "`-" + name
		}
		if !strings.Contains(string(doc), want) {
			t.Errorf("cli.md does not document run flag %s", want[1:])
		}
	}
}

// The project takes no donations: no sponsor button, no donation link.
func TestNoDonationLinks(t *testing.T) {
	if _, err := os.Stat(filepath.Join(RepoRoot, ".github", "FUNDING.yml")); err == nil {
		t.Error(".github/FUNDING.yml exists (it shows a Sponsor button)")
	}
	b, err := os.ReadFile(filepath.Join(RepoRoot, ".github", "ISSUE_TEMPLATE", "config.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(b)), "ko-fi") {
		t.Error("issue template config links to Ko-fi")
	}
}
