package integration

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// removedSurface is what 1.0 no longer has. User-facing docs must not
// teach it: an agent reading them would run commands that fail.
var removedSurface = []string{
	"--server-url", "--join-secret", "--max-viewers", "--share", "--qr", "--copy-url",
	"--url-file", "--no-fail-on-bridge", "--label", "--unit", "--strict", "--no-magic",
	"--no-unbuffer", "--output", "--webhook", "--explain", "--no-color",
	"fernsicht magic", "fernsicht url", "server_url", "max_viewers", "ghcr.io",
	"telemetry", "viewer", "signaling", "bridge", "--unbuffer", "[run]", "default_unit",
	"confidence_threshold", "confidence_window", "can unset `FERNSICHT_JOB` for",
	"ko-fi", "buy us a coffee",
}

// userDocs lists the documentation a user or an agent reads.
func userDocs(t *testing.T) []string {
	t.Helper()
	root := repoRoot
	files := []string{
		"README.md", "SECURITY.md", "cli/README.md", "site/index.html",
		"publishers/python/README.md",
	}
	for _, dir := range []string{"cli/docs", "docs", "plugins", "cli/examples"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && strings.HasSuffix(p, ".md") {
				rel, _ := filepath.Rel(root, p)
				files = append(files, rel)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return files
}

func TestDocsHaveNoRemovedSurface(t *testing.T) {
	var pats []*regexp.Regexp
	for _, tok := range removedSurface {
		pats = append(pats, regexp.MustCompile(`(?i)(^|[^A-Za-z0-9_-])`+regexp.QuoteMeta(tok)+`($|[^A-Za-z0-9_])`))
	}
	errCode := regexp.MustCompile(`\bE0\d\d\b`)
	for _, f := range userDocs(t) {
		b, err := os.ReadFile(filepath.Join(repoRoot, f))
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			for j, p := range pats {
				if p.MatchString(line) {
					t.Errorf("%s:%d mentions %q: %s", f, i+1, removedSurface[j], strings.TrimSpace(line))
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
	out, _, code := run(t, "run", "--help")
	if code != 0 {
		t.Fatalf("run --help exit %d", code)
	}
	doc, err := os.ReadFile(filepath.Join(repoRoot, "cli", "docs", "cli.md"))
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
	if _, err := os.Stat(filepath.Join(repoRoot, ".github", "FUNDING.yml")); err == nil {
		t.Error(".github/FUNDING.yml exists (it shows a Sponsor button)")
	}
	b, err := os.ReadFile(filepath.Join(repoRoot, ".github", "ISSUE_TEMPLATE", "config.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(b)), "ko-fi") {
		t.Error("issue template config links to Ko-fi")
	}
}
