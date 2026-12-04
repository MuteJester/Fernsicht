package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

var errNotExist = os.ErrNotExist

// installEnv holds installMethod's view of the machine. Paths are
// slash-separated so the Windows layouts are testable anywhere.
type installEnv struct {
	glob      func(pattern string) []string
	readFile  func(name string) ([]byte, error)
	goBinDirs []string
	// toolDirs are uv-tool and pipx environments for fernsicht, checked
	// when a copied exe sits in ~/.local/bin (uv and pipx on Windows
	// copy instead of symlinking).
	toolDirs []string
}

// installMethod guesses how the binary at exe was installed, so update
// can name the upgrade command that owns it: a curl | sh upgrade over a
// file pip or brew owns would leave that package manager confused.
//
// A Python install is recognised by pip's own record of it: a
// fernsicht-*.dist-info/RECORD in a site-packages next to the binary
// that lists the binary. A python executable nearby proves nothing (the
// python Docker images keep python3 in /usr/local/bin, where install.sh
// puts fernsicht).
func installMethod(exe string, env installEnv) string {
	exe = strings.ReplaceAll(exe, `\`, "/")
	dir, base := path.Dir(exe), path.Base(exe)

	if rec := findRecord(env, base, []string{
		dir + "/../lib/python3*/site-packages",
		dir + "/../lib/python3*/dist-packages",
		dir + "/../lib/python/site-packages", // macOS user site
		dir + "/../Lib/site-packages",        // Windows prefix or venv
		dir + "/../site-packages",            // Windows user site
	}); rec != "" {
		return pythonFlavor(rec)
	}

	lower := strings.ToLower(exe)
	switch {
	case strings.Contains(exe, "/Cellar/") || strings.Contains(lower, "/homebrew/") ||
		strings.Contains(lower, "/linuxbrew/"):
		return "brew"
	case strings.Contains(lower, "/scoop/"):
		return "scoop"
	}
	for _, g := range env.goBinDirs {
		if g != "" && strings.EqualFold(path.Clean(strings.ReplaceAll(g, `\`, "/")), dir) {
			return "go"
		}
	}
	if strings.HasSuffix(strings.ToLower(dir), "/.local/bin") {
		for _, t := range env.toolDirs {
			t = strings.ReplaceAll(t, `\`, "/")
			if rec := findRecord(env, base, []string{t + "/lib/python3*/site-packages", t + "/Lib/site-packages"}); rec != "" {
				return pythonFlavor(rec)
			}
		}
	}
	return "script"
}

// findRecord returns the first fernsicht RECORD under siteDirs that
// lists a script named base, or "".
func findRecord(env installEnv, base string, siteDirs []string) string {
	for _, sd := range siteDirs {
		for _, rec := range env.glob(path.Clean(sd) + "/fernsicht-*.dist-info/RECORD") {
			data, err := env.readFile(rec)
			if err != nil {
				continue
			}
			sc := bufio.NewScanner(bytes.NewReader(data))
			for sc.Scan() {
				name, _, _ := strings.Cut(sc.Text(), ",")
				if strings.HasPrefix(name, "..") && path.Base(name) == base {
					return rec
				}
			}
		}
	}
	return ""
}

// pythonFlavor tells pipx, uv tool and uvx environments from plain pip.
func pythonFlavor(record string) string {
	l := strings.ToLower(record)
	switch {
	case strings.Contains(l, "/pipx/"):
		return "pipx"
	case strings.Contains(l, "/uv/tools/"):
		return "uv"
	case strings.Contains(l, "/uv/") && strings.Contains(l, "/archive-v"):
		return "uvx"
	}
	return "pip"
}

// upgradeLines is what update prints to upgrade to version v.
func upgradeLines(method, v string) []string {
	switch method {
	case "pip":
		return []string{"pip install -U fernsicht"}
	case "pipx":
		return []string{"pipx upgrade fernsicht"}
	case "uv":
		return []string{"uv tool upgrade fernsicht"}
	case "uvx":
		return []string{"uvx fernsicht@latest   (uvx caches the version it first fetched)"}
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
	home, _ := os.UserHomeDir()

	var goBins []string
	if g := os.Getenv("GOBIN"); g != "" {
		goBins = append(goBins, g)
	}
	if gp := os.Getenv("GOPATH"); gp != "" {
		for _, p := range filepath.SplitList(gp) {
			goBins = append(goBins, filepath.Join(p, "bin"))
		}
	} else if home != "" {
		goBins = append(goBins, filepath.Join(home, "go", "bin"))
	}

	var tools []string
	add := func(root string, parts ...string) {
		if root != "" {
			tools = append(tools, filepath.Join(append([]string{root}, parts...)...))
		}
	}
	add(os.Getenv("UV_TOOL_DIR"), "fernsicht")
	add(os.Getenv("APPDATA"), "uv", "tools", "fernsicht")
	add(os.Getenv("PIPX_HOME"), "venvs", "fernsicht")
	add(home, ".local", "share", "uv", "tools", "fernsicht")
	add(home, ".local", "share", "pipx", "venvs", "fernsicht")
	add(home, ".local", "pipx", "venvs", "fernsicht")
	add(home, "pipx", "venvs", "fernsicht")

	return installMethod(exe, realInstallEnv(goBins, tools))
}

// realInstallEnv is installEnv over the real filesystem.
func realInstallEnv(goBins, tools []string) installEnv {
	return installEnv{
		glob: func(p string) []string {
			m, _ := filepath.Glob(filepath.FromSlash(p))
			for i := range m {
				m[i] = filepath.ToSlash(m[i])
			}
			return m
		},
		readFile:  func(p string) ([]byte, error) { return os.ReadFile(filepath.FromSlash(p)) },
		goBinDirs: goBins,
		toolDirs:  tools,
	}
}
