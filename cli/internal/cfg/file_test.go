package cfg

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func writeTOML(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, ".fernsicht.toml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoad_ParsesFullSchema(t *testing.T) {
	dir := t.TempDir()
	path := writeTOML(t, dir, `
[detection]
disable_builtin = true

[[detection.patterns]]
name = "myorch"
regex = '\[ETA: (\d+):(\d+)\] (\d+)% complete'
value_capture = 3

[[detection.patterns]]
name = "thingfile"
regex = 'Wrote (\d+) of (\d+)'
n_capture = 1
total_capture = 2
`)
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !f.Detection.DisableBuiltin {
		t.Errorf("DisableBuiltin should be true")
	}
	if len(f.Detection.Patterns) != 2 {
		t.Errorf("expected 2 patterns; got %d", len(f.Detection.Patterns))
	}
	p1 := f.Detection.Patterns[0]
	if p1.Name != "myorch" || p1.ValueCapture != 3 {
		t.Errorf("pattern 0: %+v", p1)
	}
	p2 := f.Detection.Patterns[1]
	if p2.NCapture != 1 || p2.TotalCapture != 2 {
		t.Errorf("pattern 1: %+v", p2)
	}
}

// Keys from earlier versions ([run], the confidence knobs) are
// ignored, so an old file still loads.
func TestOldConfigKeysStillLoad(t *testing.T) {
	path := writeTOML(t, t.TempDir(), `
[run]
strict = true
default_unit = "x"
qr = "always"

[detection]
confidence_window_sec = 5

[jobs]
stall_after = "20m"
`)
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if f.Jobs.StallAfter != "20m" {
		t.Errorf("StallAfter = %q", f.Jobs.StallAfter)
	}
}

func TestLoad_MissingFileReturnsErrConfigNotFound(t *testing.T) {
	_, err := Load("/no/such/path.toml")
	if !errors.Is(err, ErrConfigNotFound) {
		t.Errorf("expected ErrConfigNotFound; got %v", err)
	}
}

func TestSearchAndLoad_ExplicitPathWins(t *testing.T) {
	dir := t.TempDir()
	path := writeTOML(t, dir, `[jobs]
state_dir = "explicit"`)
	f, src, err := SearchAndLoad(path)
	if err != nil {
		t.Fatal(err)
	}
	if src != path {
		t.Errorf("src got %q want %q", src, path)
	}
	if filepath.Base(f.Jobs.StateDir) != "explicit" {
		t.Errorf("explicit path content not loaded")
	}
}

func TestSearchAndLoad_FindsInWorkingDir(t *testing.T) {
	dir := t.TempDir()
	writeTOML(t, dir, `[jobs]
state_dir = "from-cwd"`)

	oldCwd, _ := os.Getwd()
	defer os.Chdir(oldCwd)
	os.Chdir(dir)

	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // empty; force walk-up not XDG

	f, src, err := SearchAndLoad("")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(f.Jobs.StateDir) != "from-cwd" {
		t.Errorf("got %+v src=%q", f.Jobs, src)
	}
}

func TestSearchAndLoad_NoConfigReturnsNilNoError(t *testing.T) {
	dir := t.TempDir()
	oldCwd, _ := os.Getwd()
	defer os.Chdir(oldCwd)
	os.Chdir(dir)

	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "no-config"))
	t.Setenv("HOME", dir) // bound walk-up search

	f, src, err := SearchAndLoad("")
	if err != nil {
		t.Errorf("no-config case should be err=nil; got %v", err)
	}
	if f != nil || src != "" {
		t.Errorf("no-config case should return nil; got f=%v src=%q", f, src)
	}
}

func TestSearchAndLoad_HonorsXDG(t *testing.T) {
	xdg := t.TempDir()
	cfgDir := filepath.Join(xdg, "fernsicht")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"),
		[]byte(`[jobs]
state_dir = "from-xdg"`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", xdg)

	// Use a tempdir for cwd that has NO .fernsicht.toml.
	cwd := t.TempDir()
	oldCwd, _ := os.Getwd()
	defer os.Chdir(oldCwd)
	os.Chdir(cwd)
	t.Setenv("HOME", cwd) // bound walk-up

	f, src, err := SearchAndLoad("")
	if err != nil {
		t.Fatal(err)
	}
	if f == nil {
		t.Fatalf("expected XDG config to be found; src=%q", src)
	}
	if filepath.Base(f.Jobs.StateDir) != "from-xdg" {
		t.Errorf("got %+v", f.Jobs)
	}
}

func TestLoad_ParsesJobsSection(t *testing.T) {
	path := writeTOML(t, t.TempDir(), `
[jobs]
state_dir = "/tmp/fs-state"
stall_after = "20m"
retention_days = 7
log_cap_mb = 5
error_patterns = ['^FATAL', 'oops']
`)
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	j := f.Jobs
	if j.StateDir != "/tmp/fs-state" || j.StallAfter != "20m" || j.RetentionDays != 7 || j.LogCapMB != 5 {
		t.Errorf("jobs section: %+v", j)
	}
	if len(j.ErrorPatterns) != 2 || j.ErrorPatterns[0] != "^FATAL" {
		t.Errorf("error_patterns: %q", j.ErrorPatterns)
	}
}

func TestLoadStateDirRelativeToConfigFile(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".fernsicht.toml")
	if err := os.WriteFile(p, []byte("[jobs]\nstate_dir = \"pst\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "pst"); f.Jobs.StateDir != want {
		t.Errorf("state_dir = %q, want %q (relative to the config file)", f.Jobs.StateDir, want)
	}
}

func TestLoadStateDirTilde(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := t.TempDir()
	p := filepath.Join(dir, "c.toml")
	if err := os.WriteFile(p, []byte("[jobs]\nstate_dir = \"~/fs-state\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "fs-state"); f.Jobs.StateDir != want {
		t.Errorf("state_dir = %q, want %q", f.Jobs.StateDir, want)
	}
}

func TestResolveDirKeepsRootedPaths(t *testing.T) {
	cfgPath := filepath.Join(t.TempDir(), "c.toml")
	for _, p := range []string{"/srv/fs-state", `\srv\fs-state`} {
		if filepath.Separator == '/' && p[0] == '\\' {
			continue
		}
		if got := resolveDir(p, cfgPath); got != p {
			t.Errorf("resolveDir(%q) = %q, want it unchanged (rooted)", p, got)
		}
	}
}
