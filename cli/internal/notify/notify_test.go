package notify

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

var t0 = time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)

func failedRecord() job.Record {
	return job.Record{
		ID: 7, Name: "train", Host: "gpu1", State: job.StateFailed,
		Command:    []string{"python", "train.py", "--token=SECRET-ARG"},
		StartedAt:  t0,
		ElapsedSec: 42 * 60,
		Exit:       &job.Exit{Code: 1},
		Progress:   &job.Progress{Fraction: 0.63, N: 630, Total: 1000, Unit: "it", UpdatedAt: t0},
		Tail:       []string{"TAIL-LINE-OUTPUT"},
		Errors:     []job.ErrorLine{{Line: 3, Text: "ERROR-LINE-OUTPUT"}},
	}
}

func TestMessageFailed(t *testing.T) {
	title, body := Message(Event{Kind: KindEnd, Job: failedRecord()})
	if title != "fernsicht: train FAILED" {
		t.Errorf("title = %q", title)
	}
	for _, want := range []string{`job 7 "train"`, "exit 1", "42m", "63%", "gpu1"} {
		if !strings.Contains(body, want) {
			t.Errorf("body %q lacks %q", body, want)
		}
	}
	for _, leak := range []string{"TAIL-LINE-OUTPUT", "ERROR-LINE-OUTPUT", "SECRET-ARG", "train.py"} {
		if strings.Contains(title+body, leak) {
			t.Errorf("alert leaks %q: %q / %q", leak, title, body)
		}
	}
}

func TestMessageStall(t *testing.T) {
	rec := failedRecord()
	rec.State, rec.Exit, rec.Stalled, rec.QuietForSec = job.StateRunning, nil, true, 12*60
	title, body := Message(Event{Kind: KindStall, Job: rec, At: t0.Add(time.Hour)})
	if title != "fernsicht: train STALLED" {
		t.Errorf("title = %q", title)
	}
	if !strings.Contains(body, "no progress for 12m") || !strings.Contains(body, "63%") {
		t.Errorf("body = %q", body)
	}
}

func TestMessageSucceededMinimal(t *testing.T) {
	rec := job.Record{ID: 2, Name: "x", State: job.StateSucceeded, ElapsedSec: 5, Exit: &job.Exit{}}
	title, body := Message(Event{Kind: KindEnd, Job: rec})
	if title != "fernsicht: x succeeded" {
		t.Errorf("title = %q", title)
	}
	if body != `job 2 "x" succeeded after 5s` {
		t.Errorf("body = %q", body)
	}
}

func TestMessageSanitisesName(t *testing.T) {
	rec := job.Record{ID: 1, Name: "a\nb\x1b[31m", State: job.StateSucceeded, Exit: &job.Exit{}}
	title, body := Message(Event{Kind: KindEnd, Job: rec})
	if strings.ContainsAny(title+body, "\n\x1b") {
		t.Errorf("control characters kept: %q / %q", title, body)
	}
}

func TestNtfySend(t *testing.T) {
	var got *http.Request
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got, body = r, string(b)
	}))
	defer srv.Close()
	e := Event{Kind: KindEnd, Job: failedRecord()}
	if err := Ntfy(srv.URL+"/topic").Send(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	title, want := Message(e)
	if got.Method != http.MethodPost || got.URL.Path != "/topic" {
		t.Errorf("request = %s %s", got.Method, got.URL.Path)
	}
	if got.Header.Get("Title") != title || got.Header.Get("Priority") != "high" || got.Header.Get("Tags") != "x" {
		t.Errorf("headers = %v", got.Header)
	}
	if body != want {
		t.Errorf("body = %q, want %q", body, want)
	}
}

func TestNtfyTags(t *testing.T) {
	cases := map[job.State][2]string{
		job.StateSucceeded: {"low", "white_check_mark"},
		job.StateCanceled:  {"low", "stop_sign"},
	}
	for st, want := range cases {
		var hdr http.Header
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hdr = r.Header }))
		rec := failedRecord()
		rec.State = st
		if err := Ntfy(srv.URL+"/t").Send(context.Background(), Event{Kind: KindEnd, Job: rec}); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		if hdr.Get("Priority") != want[0] || hdr.Get("Tags") != want[1] {
			t.Errorf("%s: headers = %v", st, hdr)
		}
	}
	var hdr http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hdr = r.Header }))
	defer srv.Close()
	rec := failedRecord()
	rec.State = job.StateRunning
	_ = Ntfy(srv.URL+"/t").Send(context.Background(), Event{Kind: KindStall, Job: rec})
	if hdr.Get("Priority") != "default" || hdr.Get("Tags") != "warning" {
		t.Errorf("stall headers = %v", hdr)
	}
}

func TestNtfyHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	err := Ntfy(srv.URL+"/t").Send(context.Background(), Event{Kind: KindEnd, Job: failedRecord()})
	if err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("err = %v, want one naming 429", err)
	}
}

func TestCommandEnvNotShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "out")
	rec := failedRecord()
	rec.Name = `a"; touch pwned; "`
	cmd := `cd ` + dir + ` && printf '%s|%s|%s|%s|%s|%s|%s' "$FERNSICHT_EVENT" "$FERNSICHT_JOB_ID" "$FERNSICHT_JOB_NAME" "$FERNSICHT_JOB_STATE" "$FERNSICHT_JOB_EXIT" "$FERNSICHT_JOB_DURATION_SEC" "$FERNSICHT_JOB_PROGRESS" > out`
	if err := Command(cmd).Send(context.Background(), Event{Kind: KindEnd, Job: rec}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(out)
	if want := `end|7|a"; touch pwned; "|failed|1|2520|63%`; string(data) != want {
		t.Errorf("env = %q, want %q", data, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
		t.Error("the job name was executed")
	}

	rec.State, rec.Exit = job.StateRunning, nil
	if err := Command(cmd).Send(context.Background(), Event{Kind: KindStall, Job: rec}); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(out)
	if !strings.HasPrefix(string(data), "stall|7|") || !strings.Contains(string(data), "|running||") {
		t.Errorf("stall env = %q", data)
	}
}

func TestCommandFailureIsError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("sh")
	}
	if err := Command("exit 4").Send(context.Background(), Event{Kind: KindEnd, Job: failedRecord()}); err == nil {
		t.Fatal("want an error for a failing command")
	}
}

func TestDesktopArgvEscaping(t *testing.T) {
	title, body := `t "q" \ x`, `b "q" \ y`
	argv, env, err := desktopArgv("linux", title, body)
	if err != nil || argv[0] != "notify-send" || argv[len(argv)-2] != title || argv[len(argv)-1] != body {
		t.Errorf("linux argv = %q, err %v", argv, err)
	}
	argv, _, err = desktopArgv("darwin", title, body)
	if err != nil || len(argv) != 3 || argv[0] != "osascript" || argv[1] != "-e" {
		t.Fatalf("darwin argv = %q, err %v", argv, err)
	}
	if want := `display notification "b \"q\" \\ y" with title "t \"q\" \\ x"`; argv[2] != want {
		t.Errorf("darwin script = %s, want %s", argv[2], want)
	}
	argv, env, err = desktopArgv("windows", title, body)
	if err != nil || !strings.HasPrefix(strings.ToLower(argv[0]), "powershell") {
		t.Fatalf("windows argv = %q, err %v", argv, err)
	}
	if strings.Contains(strings.Join(argv, " "), `"q"`) {
		t.Errorf("windows argv splices the text: %q", argv)
	}
	if !contains(env, "FERNSICHT_TITLE="+title) || !contains(env, "FERNSICHT_BODY="+body) {
		t.Errorf("windows env = %q", env)
	}
	if _, _, err := desktopArgv("plan9", title, body); err == nil {
		t.Error("want an error for an unsupported OS")
	}
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

type fakeChan struct {
	name  string
	sleep time.Duration
	err   error
}

func (f fakeChan) Name() string { return f.name }
func (f fakeChan) Send(ctx context.Context, _ Event) error {
	select {
	case <-time.After(f.sleep):
		return f.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

type stubbornChan struct{}

func (stubbornChan) Name() string                      { return "stubborn" }
func (stubbornChan) Send(context.Context, Event) error { time.Sleep(3 * time.Second); return nil }

func TestDispatchConcurrentAndBounded(t *testing.T) {
	boom := errors.New("boom")
	chans := []Channel{fakeChan{"slow", 3 * time.Second, nil}, stubbornChan{}, fakeChan{"fast", 0, nil}, fakeChan{"bad", 0, boom}}
	start := time.Now()
	errs := Dispatch(context.Background(), chans, Event{Kind: KindEnd, Job: failedRecord()}, time.Second)
	if took := time.Since(start); took > 1500*time.Millisecond {
		t.Fatalf("Dispatch took %v", took)
	}
	if errs[0] == nil || errs[1] == nil || errs[2] != nil || !errors.Is(errs[3], boom) {
		t.Fatalf("errs = %v", errs)
	}
}

func TestWebhookEvents(t *testing.T) {
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(b))
	}))
	defer srv.Close()
	rec := failedRecord()
	_ = Webhook(srv.URL).Send(context.Background(), Event{Kind: KindEnd, Job: rec})
	rec.State = job.StateRunning
	_ = Webhook(srv.URL).Send(context.Background(), Event{Kind: KindStall, Job: rec})
	if len(bodies) != 2 || !strings.Contains(bodies[0], `"event":"job_end"`) || !strings.Contains(bodies[1], `"event":"job_stall"`) {
		t.Fatalf("bodies = %q", bodies)
	}
	if strings.Contains(bodies[0], "TAIL-LINE-OUTPUT") {
		t.Error("webhook leaks output")
	}
}

// The topic is the secret: errors that end up in logs and agent
// transcripts name the server, never the topic.
func TestNtfyErrorsHideTopic(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	ev := Event{Kind: KindEnd, Job: job.Record{Name: "x", State: job.StateFailed}}
	for _, u := range []string{srv.URL + "/fernsicht-secrettopic", "http://127.0.0.1:1/fernsicht-secrettopic"} {
		err := Ntfy(u).Send(context.Background(), ev)
		if err == nil || strings.Contains(err.Error(), "secrettopic") {
			t.Errorf("%s: err = %v", u, err)
		}
	}
}

func TestWindowsCmdLine(t *testing.T) {
	got := windowsCmdLine(`"C:\Program Files\x.exe" --flag "a b"`)
	if want := `cmd /S /C ""C:\Program Files\x.exe" --flag "a b""`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestMessageMilestone(t *testing.T) {
	r := job.Record{ID: 4, Name: "train", State: job.StateRunning, ElapsedSec: 4200, Progress: &job.Progress{Fraction: 0.52}}
	title, body := Message(Event{Kind: KindMilestone, Job: r, What: "reached 52%", Text: "when done: secret plan"})
	if title != "fernsicht: train reached 52%" || !strings.HasPrefix(body, `job 4 "train" reached 52% after 1h10m`) || strings.Contains(body+title, "secret") {
		t.Errorf("title %q body %q", title, body)
	}
}

func TestMessageStallWithoutBarSaysNoOutput(t *testing.T) {
	rec := job.Record{ID: 3, Name: "sync", State: job.StateRunning, Stalled: true, QuietForSec: 600}
	_, body := Message(Event{Kind: KindStall, Job: rec})
	if !strings.Contains(body, "no output for 10m") {
		t.Errorf("body = %q", body)
	}
}
