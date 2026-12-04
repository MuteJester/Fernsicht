package main

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// fakeFS is a slash-path file set for installMethod's seams.
type fakeFS map[string]string

func (f fakeFS) env(goBins, toolDirs []string) installEnv {
	return installEnv{
		glob: func(pattern string) []string {
			var out []string
			for p := range f {
				if ok, _ := path.Match(pattern, p); ok {
					out = append(out, p)
				}
			}
			return out
		},
		readFile: func(p string) ([]byte, error) {
			if s, ok := f[p]; ok {
				return []byte(s), nil
			}
			return nil, errNotExist
		},
		goBinDirs: goBins,
		toolDirs:  toolDirs,
	}
}

func record(script string) string {
	return "fernsicht/__init__.py,sha256=x,1\n" + script + ",sha256=y,2\nfernsicht-1.0.0.dist-info/RECORD,,\n"
}

func TestInstallMethod(t *testing.T) {
	fs := fakeFS{
		// Docker python image: python3 next to a curl-installed binary.
		"/usr/local/bin/python3": "",
		// pip install --user
		"/home/u/.local/lib/python3.12/site-packages/fernsicht-1.0.0.dist-info/RECORD": record("../../../bin/fernsicht"),
		// Debian root pip
		"/opt/deb/local/lib/python3.11/dist-packages/fernsicht-1.0.0.dist-info/RECORD": record("../../../bin/fernsicht"),
		// a venv
		"/home/u/proj/.venv/lib/python3.12/site-packages/fernsicht-1.0.0.dist-info/RECORD": record("../../../bin/fernsicht"),
		// Windows global python and Windows venv
		"C:/Python312/Lib/site-packages/fernsicht-1.0.0.dist-info/RECORD": record("../../Scripts/fernsicht.exe"),
		"C:/x/.venv/Lib/site-packages/fernsicht-1.0.0.dist-info/RECORD":   record("../../Scripts/fernsicht.exe"),
		// pipx and uv tool (Linux; the PATH entry is a symlink into these)
		"/home/u/.local/share/pipx/venvs/fernsicht/lib/python3.12/site-packages/fernsicht-1.0.0.dist-info/RECORD": record("../../../bin/fernsicht"),
		"/home/u/.local/share/uv/tools/fernsicht/lib/python3.12/site-packages/fernsicht-1.0.0.dist-info/RECORD":   record("../../../bin/fernsicht"),
		// uvx cache
		"/home/u/.cache/uv/archive-v0/abc/lib/python3.12/site-packages/fernsicht-1.0.0.dist-info/RECORD": record("../../../bin/fernsicht"),
		// uv tool on Windows copies the exe into ~\.local\bin
		"C:/Users/u/AppData/Roaming/uv/tools/fernsicht/Lib/site-packages/fernsicht-1.0.0.dist-info/RECORD": record("../../Scripts/fernsicht.exe"),
		// an old 0.1 pure blick install beside a curl binary: no script in RECORD
		"/srv/lib/python3.11/site-packages/fernsicht-0.1.2.dist-info/RECORD": record("fernsicht/_blick.py"),
	}
	env := fs.env([]string{"/home/u/go/bin"}, []string{"C:/Users/u/AppData/Roaming/uv/tools/fernsicht"})

	cases := []struct{ exe, want string }{
		{"/usr/local/bin/fernsicht", "script"},
		{"/home/u/.local/bin/fernsicht", "pip"},
		{"/opt/deb/local/bin/fernsicht", "pip"},
		{"/home/u/proj/.venv/bin/fernsicht", "pip"},
		{`C:\Python312\Scripts\fernsicht.exe`, "pip"},
		{`C:\x\.venv\Scripts\fernsicht.exe`, "pip"},
		{"/home/u/.local/share/pipx/venvs/fernsicht/bin/fernsicht", "pipx"},
		{"/home/u/.local/share/uv/tools/fernsicht/bin/fernsicht", "uv"},
		{"/home/u/.cache/uv/archive-v0/abc/bin/fernsicht", "uvx"},
		{`C:\Users\u\.local\bin\fernsicht.exe`, "uv"},
		{"/srv/bin/fernsicht", "script"},
		{"/opt/homebrew/Cellar/fernsicht/1.0.0/bin/fernsicht", "brew"},
		{"/opt/homebrew/bin/fernsicht", "brew"},
		{"/home/linuxbrew/.linuxbrew/Cellar/fernsicht/1.0.0/bin/fernsicht", "brew"},
		{`C:\Users\u\scoop\apps\fernsicht\current\fernsicht.exe`, "scoop"},
		{"/home/u/go/bin/fernsicht", "go"},
		{"/home/u/bin/fernsicht", "script"},
	}
	for _, c := range cases {
		if got := installMethod(c.exe, env); got != c.want {
			t.Errorf("installMethod(%q) = %q, want %q", c.exe, got, c.want)
		}
	}
}

func TestUpgradeLines(t *testing.T) {
	want := map[string]string{
		"pip":    "pip install -U fernsicht",
		"pipx":   "pipx upgrade fernsicht",
		"uv":     "uv tool upgrade fernsicht",
		"uvx":    "uvx fernsicht@latest",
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
}

func TestInstallMethodRealFilesystem(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) string {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	venvExe := write("venv/bin/fernsicht", "")
	write("venv/lib/python3.12/site-packages/fernsicht-1.0.0.dist-info/RECORD", record("../../../bin/fernsicht"))
	plainExe := write("usr/local/bin/fernsicht", "")
	write("usr/local/bin/python3", "")

	env := realInstallEnv(nil, nil)
	if got := installMethod(venvExe, env); got != "pip" {
		t.Errorf("venv install = %q, want pip", got)
	}
	if got := installMethod(plainExe, env); got != "script" {
		t.Errorf("script install = %q, want script", got)
	}
}
