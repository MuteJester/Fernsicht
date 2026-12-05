package alerts

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestNotifyFailureForced(t *testing.T) {
	s := NewNtfy(t)
	conf := NtfyConfig(t, s, "")
	_, errOut, code := RunIn(t, JobsDir(t), "run", "--config", conf, "--name", "boom", "--notify", "--", "sh", "-c", "exit 3")
	if code != 3 {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	got := s.Got()
	if len(got) != 1 || got[0].Title != "fernsicht: boom FAILED" || got[0].Tags != "x" {
		t.Fatalf("published %+v", got)
	}
	if !strings.Contains(got[0].Body, "(exit 3)") {
		t.Errorf("body %q", got[0].Body)
	}
}

func TestNotifyShortSuccessSkipped(t *testing.T) {
	s := NewNtfy(t)
	conf := NtfyConfig(t, s, `min_duration = "1m"`)
	if _, errOut, code := RunIn(t, JobsDir(t), "run", "--config", conf, "--", "true"); code != 0 {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	if got := s.Got(); len(got) != 0 {
		t.Fatalf("published %+v, want nothing for a short job", got)
	}
}

func TestNotifyLongSuccess(t *testing.T) {
	s := NewNtfy(t)
	conf := NtfyConfig(t, s, `min_duration = "1s"`)
	if _, errOut, code := RunIn(t, JobsDir(t), "run", "--config", conf, "--", "sleep", "2"); code != 0 {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	if got := s.Got(); len(got) != 1 || got[0].Tags != "white_check_mark" {
		t.Fatalf("published %+v", got)
	}
}

func TestNoNotifySilences(t *testing.T) {
	s := NewNtfy(t)
	conf := NtfyConfig(t, s, "")
	out := filepath.Join(t.TempDir(), "ended")
	_, errOut, code := RunIn(t, JobsDir(t), "run", "--config", conf, "--notify", "--no-notify",
		"--on-end", "touch "+out, "--", "sh", "-c", "exit 1")
	if code != 1 {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	if got := s.Got(); len(got) != 0 {
		t.Errorf("ntfy got %+v under --no-notify", got)
	}
	if _, err := os.Stat(out); err != nil {
		t.Errorf("--on-end did not run under --no-notify: %v", err)
	}
}

func TestOnEnd(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "f")
	_, errOut, code := RunIn(t, JobsDir(t), "run",
		"--on-end", `printf "%s %s" "$FERNSICHT_JOB_STATE" "$FERNSICHT_JOB_EXIT" > `+out, "--", "sh", "-c", "exit 3")
	if code != 3 {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	if data, _ := os.ReadFile(out); string(data) != "failed 3" {
		t.Fatalf("on-end wrote %q", data)
	}
}

func TestStallAlert(t *testing.T) {
	s := NewNtfy(t)
	conf := NtfyConfig(t, s, `min_duration = "1s"`)
	_, errOut, code := RunIn(t, JobsDir(t), "run", "--config", conf, "--stall-after", "1s", "--", "sh", "-c", "echo x; sleep 4")
	if code != 0 {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
	got := s.Got()
	if len(got) != 2 || got[0].Tags != "warning" || !strings.HasSuffix(got[0].Title, "STALLED") || got[1].Tags != "white_check_mark" {
		t.Fatalf("published %+v, want one stall then the end", got)
	}
}

func TestNotifyDetachedJob(t *testing.T) {
	s := NewNtfy(t)
	conf := NtfyConfig(t, s, "")
	dir := JobsDir(t)
	out, errOut, code := RunIn(t, dir, "run", "-d", "--config", conf, "--notify", "--name", "bg", "--", "sh", "-c", "sleep 1; exit 1")
	if code != 0 {
		t.Fatalf("run -d exit %d stdout %q stderr %q", code, out, errOut)
	}
	RunIn(t, dir, "wait", "bg", "--timeout", "20s")
	deadline := time.Now().Add(8 * time.Second)
	for len(s.Got()) == 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if got := s.Got(); len(got) != 1 || got[0].Title != "fernsicht: bg FAILED" {
		t.Fatalf("published %+v", got)
	}
}

func TestNoChannelsNoAlerts(t *testing.T) {
	conf := NotifyConfig(t, `on = ["failed"]`)
	_, errOut, code := RunIn(t, JobsDir(t), "run", "--config", conf, "--notify", "--", "sh", "-c", "exit 5")
	if code != 5 {
		t.Fatalf("exit %d", code)
	}
	if strings.Contains(errOut, "notify") {
		t.Fatalf("stderr mentions notify: %q", errOut)
	}
}

func TestEndAlertBounded(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() { close(release); srv.Close() })
	conf := NotifyConfig(t, `ntfy_url = "`+srv.URL+`/t"`)
	start := time.Now()
	_, errOut, code := RunIn(t, JobsDir(t), "run", "--config", conf, "--notify", "--", "true")
	if took := time.Since(start); took > 8*time.Second {
		t.Fatalf("run took %v with a hanging ntfy server", took)
	}
	if code != 0 || !strings.Contains(errOut, "[fernsicht] warn: notify ntfy:") {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
}

func TestInvalidNotifyConfig(t *testing.T) {
	conf := NotifyConfig(t, `min_duration = "soon"`)
	_, errOut, code := RunIn(t, JobsDir(t), "run", "--config", conf, "--", "true")
	if code != 2 || !strings.Contains(errOut, "min_duration") {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
}
