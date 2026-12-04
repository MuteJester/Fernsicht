package doctor

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MuteJester/fernsicht/cli/internal/cfg"
)

func TestPlatformSupport_RecognizesCurrentPlatform(t *testing.T) {
	cfg := Config{}.defaults()
	res := cfg.checkPlatformSupport(context.Background())
	if res.Status != StatusPass {
		t.Errorf("expected PASS for current platform; got %v (%s)",
			res.Status, res.Detail)
	}
}

func TestStateDir_OKAndMode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	res := Config{StateDir: dir}.checkStateDir(context.Background())
	if res.Status != StatusPass || !strings.Contains(res.Detail, dir) {
		t.Errorf("want PASS showing the path; got %v: %s", res.Status, res.Detail)
	}
	if runtime.GOOS == "windows" {
		return
	}
	loose := t.TempDir()
	if err := os.Chmod(loose, 0o755); err != nil {
		t.Fatal(err)
	}
	if res := (Config{StateDir: loose}).checkStateDir(context.Background()); res.Status != StatusWarn {
		t.Errorf("0755 dir: want WARN; got %v: %s", res.Status, res.Detail)
	}
}

func TestStateDir_UnwritableFails(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs unix permissions and a non-root user")
	}
	ro := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	res := Config{StateDir: ro}.checkStateDir(context.Background())
	if res.Status != StatusFail || !strings.Contains(res.Hint, "E060") {
		t.Errorf("want FAIL with E060; got %v: %s / %s", res.Status, res.Detail, res.Hint)
	}
}

func TestDetachedStart_BadExeFails(t *testing.T) {
	res := Config{Exe: filepath.Join(t.TempDir(), "nope")}.checkDetachedStart(context.Background())
	if res.Status != StatusFail {
		t.Errorf("want FAIL for missing binary; got %v: %s", res.Status, res.Detail)
	}
}

func TestDefaultChecks_NoNetworkChecks(t *testing.T) {
	var names []string
	for _, c := range DefaultChecks(Config{StateDir: t.TempDir()}) {
		names = append(names, c.Name)
	}
	all := strings.Join(names, ",")
	for _, want := range []string{"state directory", "detached start"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing check %q in %s", want, all)
		}
	}
	for _, bad := range []string{"DNS", "tcp", "tls", "signaling", "proxy"} {
		if strings.Contains(all, bad) {
			t.Errorf("unexpected check %q in %s", bad, all)
		}
	}
}

func TestRunner_AggregatesWorstStatus(t *testing.T) {
	checks := []Check{
		{Name: "passing", Run: func(_ context.Context) Result {
			return Result{Status: StatusPass}
		}},
		{Name: "warning", Run: func(_ context.Context) Result {
			return Result{Status: StatusWarn}
		}},
		{Name: "passing-2", Run: func(_ context.Context) Result {
			return Result{Status: StatusPass}
		}},
	}
	var buf strings.Builder
	r := &Runner{Out: &buf, NoColor: true}
	worst := r.Run(context.Background(), checks)
	if worst != StatusWarn {
		t.Errorf("expected worst=WARN; got %v", worst)
	}
}

func TestRunner_FAILDominatesWARN(t *testing.T) {
	checks := []Check{
		{Name: "warning", Run: func(_ context.Context) Result {
			return Result{Status: StatusWarn}
		}},
		{Name: "failing", Run: func(_ context.Context) Result {
			return Result{Status: StatusFail, Hint: "fix me"}
		}},
	}
	var buf strings.Builder
	r := &Runner{Out: &buf, NoColor: true}
	worst := r.Run(context.Background(), checks)
	if worst != StatusFail {
		t.Errorf("expected FAIL; got %v", worst)
	}
	if !strings.Contains(buf.String(), "fix me") {
		t.Errorf("expected hint in output; got: %q", buf.String())
	}
}

func TestRunner_SkipNeverRaisesWorst(t *testing.T) {
	pass := Check{Name: "p", Run: func(_ context.Context) Result { return Result{Status: StatusPass} }}
	skip := Check{Name: "s", Run: func(_ context.Context) Result { return Result{Status: StatusSkip} }}
	fail := Check{Name: "f", Run: func(_ context.Context) Result { return Result{Status: StatusFail} }}
	r := &Runner{Out: &strings.Builder{}, NoColor: true}
	if w := r.Run(context.Background(), []Check{pass, skip}); w != StatusPass {
		t.Errorf("Pass+Skip: want PASS, got %v", w)
	}
	if w := r.Run(context.Background(), []Check{pass, skip, fail}); w != StatusFail {
		t.Errorf("Pass+Skip+Fail: want FAIL, got %v", w)
	}
}

func TestCheckNotify(t *testing.T) {
	r := Config{}.checkNotify(context.Background())
	if r.Status != StatusPass || !strings.Contains(r.Detail, "fernsicht notify setup") {
		t.Errorf("none: %+v", r)
	}
	r = Config{Notify: &cfg.NotifySection{NtfyURL: "https://ntfy.sh/x", Command: "true"}}.checkNotify(context.Background())
	if r.Status != StatusPass || r.Detail != "ntfy, command" {
		t.Errorf("configured: %+v", r)
	}
	r = Config{Notify: &cfg.NotifySection{MinDuration: "soon"}}.checkNotify(context.Background())
	if r.Status != StatusFail || !strings.Contains(r.Detail, "min_duration") {
		t.Errorf("invalid: %+v", r)
	}
}

func TestTelemetryNamesNetworkCalls(t *testing.T) {
	r := Config{}.checkTelemetry(context.Background())
	if strings.Contains(r.Detail, "only network call is your own --webhook") || !strings.Contains(r.Detail, "alerts") {
		t.Errorf("detail = %q", r.Detail)
	}
}
