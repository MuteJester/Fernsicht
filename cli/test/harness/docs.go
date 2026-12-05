package harness

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// RemovedSurface is what 1.0 no longer has. User-facing docs must not
// teach it: an agent reading them would run commands that fail.
var RemovedSurface = []string{
	"--server-url", "--join-secret", "--max-viewers", "--share", "--qr", "--copy-url",
	"--url-file", "--no-fail-on-bridge", "--label", "--unit", "--strict", "--no-magic",
	"--no-unbuffer", "--output", "--webhook", "--explain", "--no-color",
	"fernsicht magic", "fernsicht url", "server_url", "max_viewers", "ghcr.io",
	"telemetry", "viewer", "signaling", "bridge", "--unbuffer", "[run]", "default_unit",
	"confidence_threshold", "confidence_window", "can unset `FERNSICHT_JOB` for",
	"ko-fi", "buy us a coffee",
}

// UserDocs lists the documentation a user or an agent reads.
func UserDocs(t *testing.T) []string {
	t.Helper()
	root := RepoRoot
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
