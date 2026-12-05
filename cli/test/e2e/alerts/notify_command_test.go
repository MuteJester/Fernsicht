package alerts

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestNotifyCmdSetupTestStatus(t *testing.T) {
	s := NewNtfy(t)
	conf := filepath.Join(t.TempDir(), "fernsicht", "config.toml")
	out, errOut, code := NotifyCmd(t, nil, "setup", "--config", conf, "--server", s.URL+"/")
	if code != 0 {
		t.Fatalf("setup exit %d stderr %q", code, errOut)
	}
	url := regexp.MustCompile(regexp.QuoteMeta(s.URL) + `/fernsicht-[a-z2-7]{26}`).FindString(out)
	if url == "" {
		t.Fatalf("setup output lacks the topic URL: %q", out)
	}
	if strings.Contains(out, "█") || strings.Contains(out, "▀") {
		t.Errorf("QR printed off a terminal: %q", out)
	}
	data, _ := os.ReadFile(conf)
	if !strings.Contains(string(data), `ntfy_url = "`+url+`"`) {
		t.Fatalf("config = %q", data)
	}

	if _, errOut, code := NotifyCmd(t, nil, "setup", "--config", conf); code != 1 || !strings.Contains(errOut, "--force") {
		t.Errorf("second setup exit %d stderr %q", code, errOut)
	}

	out, errOut, code = NotifyCmd(t, nil, "test", "--config", conf)
	if code != 0 || !strings.Contains(out, "ok  ntfy") {
		t.Fatalf("test exit %d stdout %q stderr %q", code, out, errOut)
	}
	if got := s.Got(); len(got) != 1 || got[0].Title != "fernsicht: test succeeded" {
		t.Fatalf("published %+v", got)
	}

	out, _, code = NotifyCmd(t, nil, "--config", conf)
	if code != 0 || !strings.Contains(out, "ntfy  "+url) || !strings.Contains(out, "on: failed, stalled, succeeded") {
		t.Errorf("status exit %d stdout %q", code, out)
	}
}

func TestNotifyCmdTestFailureExit1(t *testing.T) {
	conf := NotifyConfig(t, `ntfy_url = "http://127.0.0.1:1/t"`)
	out, _, code := NotifyCmd(t, nil, "test", "--config", conf)
	if code != 1 || !strings.Contains(out, "FAIL ntfy:") {
		t.Errorf("exit %d stdout %q", code, out)
	}
}

func TestNotifyCmdNothingConfigured(t *testing.T) {
	env := []string{"XDG_CONFIG_HOME=" + t.TempDir(), "HOME=" + t.TempDir()}
	_, errOut, code := NotifyCmd(t, env, "test")
	if code != 2 || !strings.Contains(errOut, "no alert channels configured; run: fernsicht notify setup") {
		t.Errorf("test exit %d stderr %q", code, errOut)
	}
	out, _, code := NotifyCmd(t, env)
	if code != 0 || !strings.Contains(out, "fernsicht notify setup") {
		t.Errorf("status exit %d stdout %q", code, out)
	}
}

// [notify] lives in the user config; a project's .fernsicht.toml
// without a [notify] table must not switch alerts off.
func TestNotifyUserConfigUnderProjectConfig(t *testing.T) {
	s := NewNtfy(t)
	xdg := t.TempDir()
	if err := os.MkdirAll(filepath.Join(xdg, "fernsicht"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg, "fernsicht", "config.toml"),
		[]byte("[notify]\nntfy_url = \""+s.URL+"/t\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, ".fernsicht.toml"), []byte("[jobs]\nstall_after = \"5m\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(Fernsicht(t), "run", "--notify", "--", "sh", "-c", "exit 1")
	cmd.Dir = proj
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+xdg, "HOME="+proj, "FERNSICHT_STATE_DIR="+JobsDir(t))
	_ = cmd.Run()
	if got := s.Got(); len(got) != 1 {
		t.Fatalf("published %+v, want the user config's alert", got)
	}
}

// A broken user config must not stop jobs in a project with its own
// config; alerts are skipped with a warning.
func TestBrokenUserConfigDoesNotBreakRun(t *testing.T) {
	xdg := t.TempDir()
	if err := os.MkdirAll(filepath.Join(xdg, "fernsicht"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg, "fernsicht", "config.toml"), []byte("[notify\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, ".fernsicht.toml"), []byte("[jobs]\nstall_after = \"15m\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(Fernsicht(t), "run", "--", "true")
	cmd.Dir = proj
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+xdg, "HOME="+proj, "FERNSICHT_STATE_DIR="+JobsDir(t))
	var se strings.Builder
	cmd.Stderr = &se
	if err := cmd.Run(); err != nil {
		t.Fatalf("run: %v, stderr %q", err, se.String())
	}
	if !strings.Contains(se.String(), "warn") || !strings.Contains(se.String(), "alerts") {
		t.Errorf("stderr = %q, want a warning about alerts", se.String())
	}
}

// Tests never read the developer's own config: a real ntfy topic there
// would get pushes from every test job.
func TestIntegrationIsolatesUserConfig(t *testing.T) {
	if x := os.Getenv("XDG_CONFIG_HOME"); x == "" || !strings.HasPrefix(x, TempRoot()) {
		t.Fatalf("XDG_CONFIG_HOME = %q, want a dir under %s", x, TempRoot())
	}
}

func TestNotifySetupDesktop(t *testing.T) {
	s := NewNtfy(t)
	conf := filepath.Join(t.TempDir(), "config.toml")
	if _, errOut, code := NotifyCmd(t, nil, "setup", "--desktop", "--config", conf, "--server", s.URL); code != 0 {
		t.Fatalf("setup --desktop exit %d: %s", code, errOut)
	}
	data, _ := os.ReadFile(conf)
	if !strings.Contains(string(data), "desktop = true") {
		t.Errorf("config = %q", data)
	}
	// --force replaces the topic; status shows the channels.
	before, _ := os.ReadFile(conf)
	if _, errOut, code := NotifyCmd(t, nil, "setup", "--force", "--config", conf, "--server", s.URL); code != 0 {
		t.Fatalf("setup --force: exit %d %s", code, errOut)
	}
	after, _ := os.ReadFile(conf)
	if string(after) == string(before) || !strings.Contains(string(after), "ntfy_url") {
		t.Errorf("--force kept the old topic:\n%s", after)
	}
	out, _, code := NotifyCmd(t, nil, "status", "--config", conf)
	if code != 0 || !strings.Contains(out, "ntfy") || !strings.Contains(out, "desktop") {
		t.Errorf("status: exit %d %q", code, out)
	}
}
