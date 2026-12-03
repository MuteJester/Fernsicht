// Phase 4 integration tests: config file, custom patterns, --output
// json, --webhook.
package integration

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// --- --pattern: custom regex from CLI ---

func TestPhase4_CustomPatternFlag(t *testing.T) {
	// Custom regex: matches lines like "step 50/100" with our own
	// shape. Two consecutive matches → confidence locks → ticks fire.
	_, errOut, code := run(t, "run", "--no-pty", "--debug",
		"--pattern", `progress (\d+)`,
		"--",
		"bash", "-c", `
echo "starting"
echo "progress 25"
echo "progress 50"
echo "progress 75"
echo "done"
`)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errOut)
	}
	if !strings.Contains(errOut, "[parse] custom:flag-1") {
		t.Errorf("expected '[parse] custom:flag-1' lines; got: %q", errOut)
	}
}

// --- --pattern: invalid regex caught at startup ---

func TestPhase4_InvalidPatternRejectedAtStartup(t *testing.T) {
	_, errOut, code := run(t, "run", "--no-pty",
		"--pattern", `(invalid`,
		"--",
		"echo", "x")
	if code != 2 {
		t.Errorf("expected exit 2 for invalid regex; got %d", code)
	}
	if !strings.Contains(errOut, "invalid regex") {
		t.Errorf("expected 'invalid regex' in stderr; got: %q", errOut)
	}
}

// --- .fernsicht.toml config loading ---

func TestPhase4_ConfigFileLoaded_PatternsApplied(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ".fernsicht.toml")
	cfgContent := `
[run]
default_unit = "epoch"

[[detection.patterns]]
name = "myorch"
regex = 'progress (\d+)/(\d+)'
n_capture = 1
total_capture = 2
`
	if err := os.WriteFile(cfgPath, []byte(cfgContent), 0o644); err != nil {
		t.Fatal(err)
	}

	_, errOut, code := run(t, "run", "--no-pty", "--debug",
		"--config", cfgPath,
		"--",
		"bash", "-c", `
echo "progress 25/100"
echo "progress 50/100"
echo "progress 75/100"
`)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errOut)
	}
	if !strings.Contains(errOut, "custom:myorch") {
		t.Errorf("expected 'custom:myorch' parser to fire; got: %q", errOut)
	}
}

func TestPhase4_ConfigFileMissingIsSilent(t *testing.T) {
	_, errOut, code := run(t, "run", "--no-pty",
		"--config", "/no/such/config.toml",
		"--",
		"echo", "ok")
	// Explicit missing config → error (per Load contract).
	if code != 2 {
		t.Errorf("expected exit 2 for missing explicit config; got %d", code)
	}
	if !strings.Contains(errOut, "config load") {
		t.Errorf("expected config-load error; got: %q", errOut)
	}
}

// --- --output json ---

func TestPhase4_OutputJSONStreamsEvents(t *testing.T) {
	out, _, code := run(t, "run", "--no-pty",
		"--output", "json",
		"--",
		"echo", "x")
	if code != 0 {
		t.Fatal(code)
	}
	// Expect at least: job_start + job_end JSON lines on stdout.
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var startSeen, endSeen bool
	for _, line := range lines {
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		switch ev["event"] {
		case "job_start":
			startSeen = ev["id"] != nil && ev["dir"] != nil
		case "job_end":
			endSeen = ev["state"] == "succeeded" && ev["exit_code"] == float64(0)
		}
	}
	if !startSeen {
		t.Errorf("expected job_start event (with id, dir) in stdout; got: %q", out)
	}
	if !endSeen {
		t.Errorf("expected job_end event (succeeded, exit_code 0) in stdout; got: %q", out)
	}
}

func TestPhase4_OutputJSONInvalidValueRejected(t *testing.T) {
	_, errOut, code := run(t, "run", "--no-pty",
		"--output", "yaml",
		"--",
		"echo", "x")
	if code != 2 {
		t.Errorf("expected exit 2 for unknown output mode; got %d", code)
	}
	if !strings.Contains(errOut, "unknown mode") {
		t.Errorf("expected 'unknown mode' error; got: %q", errOut)
	}
}

// --- --webhook ---

func TestPhase4_WebhookPostsOnExit(t *testing.T) {
	var received atomic.Bool
	var capturedMu sync.Mutex
	var captured webhookCapture

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var p webhookCapture
		if err := json.Unmarshal(body, &p); err == nil {
			capturedMu.Lock()
			captured = p
			capturedMu.Unlock()
			received.Store(true)
		}
		w.WriteHeader(200)
	}))
	defer srv.Close()

	_, _, code := run(t, "run", "--no-pty",
		"--webhook", srv.URL,
		"--",
		"echo", "ok")
	if code != 0 {
		t.Fatal(code)
	}

	// Webhook is async; give it a moment.
	deadline := time.Now().Add(2 * time.Second)
	for !received.Load() && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if !received.Load() {
		t.Fatal("webhook was not POSTed within 2s of exit")
	}

	capturedMu.Lock()
	defer capturedMu.Unlock()
	if captured.Event != "job_end" {
		t.Errorf("event got %q want job_end", captured.Event)
	}
	if captured.Job.ID <= 0 {
		t.Errorf("expected a positive job id; got %d", captured.Job.ID)
	}
	if captured.Job.Exit == nil || captured.Job.Exit.Code != 0 {
		t.Errorf("job.exit got %+v want code 0", captured.Job.Exit)
	}
	if len(captured.Job.Command) != 2 || captured.Job.Command[0] != "echo" {
		t.Errorf("job.command got %q want [echo ok]", captured.Job.Command)
	}
}

type webhookCapture struct {
	Event string `json:"event"`
	Job   struct {
		ID      int      `json:"id"`
		State   string   `json:"state"`
		Command []string `json:"command"`
		Exit    *struct {
			Code int `json:"code"`
		} `json:"exit"`
	} `json:"job"`
}

// safeBuf is a goroutine-safe stand-in for bytes.Buffer used by
// concurrent stderr-readers. cmd.Stderr is read from the os/exec
// goroutine; tests read from the test goroutine.
type safeBuf struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *safeBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}
func (b *safeBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// --- --unit override ---

func TestPhase4_UnitFlag(t *testing.T) {
	// The unit only shows up in the job record; here we just verify
	// the wrap pipeline accepts the flag and ticks succeed.
	_, errOut, code := run(t, "run", "--no-pty", "--debug",
		"--unit", "batch",
		"--",
		"bash", "-c", `
echo "Training: 50%|####| 50/100 [00:00<00:00, 1.0it/s]"
echo "Training: 75%|####| 75/100 [00:00<00:00, 1.0it/s]"
echo "Training: 100%|####| 100/100 [00:00<00:00, 1.0it/s]"
`)
	if code != 0 {
		t.Fatalf("exit %d, stderr: %s", code, errOut)
	}
	if !strings.Contains(errOut, "[parse] tqdm") {
		t.Errorf("expected '[parse] tqdm' lines; got: %q", errOut)
	}
}
