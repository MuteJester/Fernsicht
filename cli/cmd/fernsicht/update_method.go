package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// installMethod guesses how the binary at exe was installed, so update
// can name the upgrade command that owns it. A curl | sh upgrade over a
// pip- or brew-owned file would leave that package manager confused.
//
// Paths are split on both separators so the Windows cases are testable
// anywhere. exists and goBinDirs are seams for the tests.
func installMethod(exe string, exists func(string) bool, goBinDirs []string) string {
	cut := strings.LastIndexAny(exe, `/\`)
	if cut < 0 {
		return "script"
	}
	dir, sep := exe[:cut], exe[cut:cut+1]
	for _, py := range []string{"python", "python3", "python.exe"} {
		if exists(dir + sep + py) {
			return "pip" // a venv's bin/ or Scripts/: pip, uv tool, pipx
		}
	}
	slashed := strings.ReplaceAll(exe, `\`, "/")
	lower := strings.ToLower(slashed)
	switch {
	case strings.Contains(slashed, "/Cellar/") || strings.Contains(lower, "/homebrew/") ||
		strings.Contains(lower, "/linuxbrew/"):
		return "brew"
	case strings.Contains(lower, "/scoop/"):
		return "scoop"
	}
	for _, g := range goBinDirs {
		if g != "" && filepath.Clean(g) == filepath.Clean(dir) {
			return "go"
		}
	}
	return "script"
}

// upgradeLines is what update prints to upgrade to version v.
func upgradeLines(method, v string) []string {
	switch method {
	case "pip":
		return []string{"pip install -U fernsicht  (or: uv tool upgrade fernsicht / pipx upgrade fernsicht)"}
	case "brew":
		return []string{"brew upgrade fernsicht"}
	case "scoop":
		return []string{"scoop update fernsicht"}
	case "go":
		return []string{"go install github.com/MuteJester/fernsicht/cli/cmd/fernsicht@latest"}
	}
	return []string{
		fmt.Sprintf("curl -fsSL https://github.com/MuteJester/Fernsicht/releases/download/cli/v%s/install.sh | VERSION=cli/v%s sh", v, v),
		"",
		"# or for Windows:",
		fmt.Sprintf("$env:VERSION = \"cli/v%s\"; irm https://github.com/MuteJester/Fernsicht/releases/download/cli/v%s/install.ps1 | iex", v, v),
	}
}

// currentInstallMethod applies installMethod to the running binary.
func currentInstallMethod() string {
	exe, err := os.Executable()
	if err != nil {
		return "script"
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	var goBins []string
	if g := os.Getenv("GOBIN"); g != "" {
		goBins = append(goBins, g)
	}
	if gp := os.Getenv("GOPATH"); gp != "" {
		for _, p := range filepath.SplitList(gp) {
			goBins = append(goBins, filepath.Join(p, "bin"))
		}
	} else if home, err := os.UserHomeDir(); err == nil {
		goBins = append(goBins, filepath.Join(home, "go", "bin"))
	}
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	return installMethod(exe, exists, goBins)
}
