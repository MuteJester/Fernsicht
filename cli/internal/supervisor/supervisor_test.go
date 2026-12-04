//go:build unix

package supervisor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
	"github.com/MuteJester/fernsicht/cli/internal/notify"
	"github.com/MuteJester/fernsicht/cli/internal/webhook"
	"github.com/MuteJester/fernsicht/cli/internal/wrap"
)

func newJob(t *testing.T) (*job.Store, *job.Record) {
	t.Helper()
	st, err := job.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	rec := &job.Record{State: job.StateStarting, StartedAt: now, HeartbeatAt: now}
	if err := st.Create(rec); err != nil {
		t.Fatal(err)
	}
	return st, rec
}

func shOpts(script string, out io.Writer) wrap.Options {
	return wrap.Options{Command: "sh", Args: []string{"-c", script}, NoPty: true,
		Stdin: bytes.NewReader(nil), Stdout: out, Stderr: out, ErrLog: io.Discard}
}

func TestRunRecordsOutcome(t *testing.T) {
	st, rec := newJob(t)
	var out bytes.Buffer
	final, res, err := Run(context.Background(), Options{Store: st, Record: rec,
		Wrap: shOpts("echo hi; exit 3", &out), ErrLog: io.Discard})
	if err != nil || res.ExitCode != 3 {
		t.Fatalf("res %+v err %v", res, err)
	}
	if out.String() != "hi\n" {
		t.Errorf("passthrough %q", out.String())
	}
	if final.State != job.StateFailed || final.Exit == nil || final.Exit.Code != 3 || final.PID <= 0 {
		t.Errorf("final %+v", final)
	}
	if final.LogPath != filepath.Join(st.JobDir(rec.ID), "output.log") {
		t.Errorf("log path %q", final.LogPath)
	}
	disk, err := st.Read(rec.ID)
	if err != nil || disk.State != job.StateFailed || len(disk.Tail) != 1 || disk.Tail[0] != "hi" {
		t.Errorf("job.json %+v (%v)", disk, err)
	}
}

func TestRunStopRequestCancels(t *testing.T) {
	st, rec := newJob(t)
	go func() {
		time.Sleep(200 * time.Millisecond)
		_ = st.RequestStop(rec.ID)
	}()
	start := time.Now()
	final, res, err := Run(context.Background(), Options{Store: st, Record: rec,
		Wrap: shOpts("exec sleep 30", io.Discard), ErrLog: io.Discard})
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("stop took %s", took)
	}
	if final.State != job.StateCanceled || !res.Canceled {
		t.Errorf("state %q canceled %v", final.State, res.Canceled)
	}
	if final.Exit == nil || final.Exit.Signal == nil || *final.Exit.Signal != 15 {
		t.Errorf("exit %+v, want signal 15", final.Exit)
	}
}

func TestRunSpawnFailure(t *testing.T) {
	st, rec := newJob(t)
	o := shOpts("", io.Discard)
	o.Command, o.Args = "/nonexistent/fernsicht-test", nil
	final, _, err := Run(context.Background(), Options{Store: st, Record: rec, Wrap: o, ErrLog: io.Discard})
	if !errors.Is(err, wrap.ErrSpawnFailed) {
		t.Fatalf("err %v", err)
	}
	if final.State != job.StateFailed || final.Exit.Code != 254 || final.Error == "" {
		t.Errorf("final %+v", final)
	}
}

func TestRunWebhook(t *testing.T) {
	got := make(chan webhook.Payload, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p webhook.Payload
		_ = json.NewDecoder(r.Body).Decode(&p)
		got <- p
	}))
	defer srv.Close()
	st, rec := newJob(t)
	if _, _, err := Run(context.Background(), Options{Store: st, Record: rec,
		Wrap: shOpts("true", io.Discard), ErrLog: io.Discard,
		Alerts: &notify.Plan{Explicit: []notify.Channel{notify.Webhook(srv.URL)}}}); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-got:
		if p.Event != "job_end" || p.Job.ID != rec.ID || p.Job.State != job.StateSucceeded {
			t.Errorf("payload %+v", p)
		}
	default:
		t.Fatal("webhook not posted before Run returned")
	}
}

func TestRunRecorderUnavailable(t *testing.T) {
	st, err := job.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rec := &job.Record{ID: 99} // its directory was never created
	var out bytes.Buffer
	_, _, err = Run(context.Background(), Options{Store: st, Record: rec,
		Wrap: shOpts("echo ran", &out), ErrLog: io.Discard})
	if !errors.Is(err, ErrRecorder) {
		t.Fatalf("err %v, want ErrRecorder", err)
	}
	if out.Len() != 0 {
		t.Errorf("command ran without recording: %q", out.String())
	}
}

func TestSpawnDetachedNewSession(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "supervisor.log")
	pid, err := SpawnDetached("/bin/sh", []string{"-c", "echo out; echo err >&2"}, logPath)
	if err != nil || pid <= 0 {
		t.Fatalf("pid %d err %v", pid, err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		data, _ := os.ReadFile(logPath)
		if bytes.Contains(data, []byte("out")) && bytes.Contains(data, []byte("err")) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("log %q", data)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
