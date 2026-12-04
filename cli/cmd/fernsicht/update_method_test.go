package main

import (
	"strings"
	"testing"
)

func TestInstallMethod(t *testing.T) {
	files := map[string]bool{
		"/home/u/.venv/bin/python3":                          true,
		"/home/u/.local/share/uv/tools/fernsicht/bin/python": true,
		`C:\x\.venv\Scripts\python.exe`:                      true,
	}
	exists := func(p string) bool { return files[p] }
	goBins := []string{"/home/u/go/bin"}

	cases := []struct{ exe, want string }{
		{"/home/u/.venv/bin/fernsicht", "pip"},
		{"/home/u/.local/share/uv/tools/fernsicht/bin/fernsicht", "pip"},
		{`C:\x\.venv\Scripts\fernsicht.exe`, "pip"},
		{"/opt/homebrew/Cellar/fernsicht/1.0.0/bin/fernsicht", "brew"},
		{"/opt/homebrew/bin/fernsicht", "brew"},
		{"/home/linuxbrew/.linuxbrew/Cellar/fernsicht/1.0.0/bin/fernsicht", "brew"},
		{`C:\Users\u\scoop\apps\fernsicht\current\fernsicht.exe`, "scoop"},
		{"/home/u/go/bin/fernsicht", "go"},
		{"/usr/local/bin/fernsicht", "script"},
		{"/home/u/.local/bin/fernsicht", "script"},
	}
	for _, c := range cases {
		if got := installMethod(c.exe, exists, goBins); got != c.want {
			t.Errorf("installMethod(%q) = %q, want %q", c.exe, got, c.want)
		}
	}
}

func TestUpgradeLines(t *testing.T) {
	want := map[string]string{
		"pip":    "pip install -U fernsicht",
		"brew":   "brew upgrade fernsicht",
		"scoop":  "scoop update fernsicht",
		"go":     "go install github.com/MuteJester/fernsicht/cli/cmd/fernsicht@latest",
		"script": "install.sh | VERSION=cli/v1.2.3 sh",
	}
	for method, frag := range want {
		got := strings.Join(upgradeLines(method, "1.2.3"), "\n")
		if !strings.Contains(got, frag) {
			t.Errorf("upgradeLines(%q) = %q, want it to contain %q", method, got, frag)
		}
		if method != "script" && strings.Contains(got, "install.sh") {
			t.Errorf("upgradeLines(%q) mentions install.sh: %q", method, got)
		}
	}
	if pip := strings.Join(upgradeLines("pip", "1.2.3"), "\n"); !strings.Contains(pip, "uv tool upgrade fernsicht") ||
		!strings.Contains(pip, "pipx upgrade fernsicht") {
		t.Errorf("pip lines miss uv/pipx: %q", pip)
	}
}
