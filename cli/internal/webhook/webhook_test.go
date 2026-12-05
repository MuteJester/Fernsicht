package webhook

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/MuteJester/fernsicht/cli/internal/job"
)

// Alerts never carry the job's output (spec §5.8/§10): the payload has
// no tail and no errors, even when the record has both.
func TestSendOmitsOutput(t *testing.T) {
	got := make(chan []byte, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got <- b
	}))
	defer srv.Close()

	rec := job.Record{ID: 7, State: job.StateFailed, Exit: &job.Exit{Code: 1},
		Tail:   []string{"secret-token=abc"},
		Errors: []job.ErrorLine{{Line: 3, Text: "ValueError: secret"}}}
	if err := New().Send(context.Background(), srv.URL, Payload{Event: "job_end", Job: rec}); err != nil {
		t.Fatal(err)
	}
	body := <-got
	var p struct {
		Event string                     `json:"event"`
		Job   map[string]json.RawMessage `json:"job"`
	}
	if err := json.Unmarshal(body, &p); err != nil {
		t.Fatalf("payload %q: %v", body, err)
	}
	if p.Event != "job_end" || string(p.Job["id"]) != "7" || string(p.Job["state"]) != `"failed"` {
		t.Fatalf("payload %s", body)
	}
	for _, k := range []string{"tail", "errors"} {
		if _, ok := p.Job[k]; ok {
			t.Errorf("payload carries %q: %s", k, body)
		}
	}
	if len(rec.Tail) != 1 || len(rec.Errors) != 1 {
		t.Error("caller's record mutated")
	}
}

func TestSendErrorHidesURLPath(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer srv.Close()
	for _, u := range []string{srv.URL + "/hooks/SECRET-TOKEN", "http://127.0.0.1:1/hooks/SECRET-TOKEN"} {
		err := New().Send(context.Background(), u, Payload{Event: "job_end"})
		if err == nil {
			t.Fatalf("%s: no error", u)
		}
		if strings.Contains(err.Error(), "SECRET-TOKEN") || strings.Contains(err.Error(), "/hooks") {
			t.Errorf("error leaks the URL path: %v", err)
		}
		if !strings.Contains(err.Error(), "127.0.0.1") {
			t.Errorf("error lacks the host: %v", err)
		}
	}
}

func TestSendBadURLHidesIt(t *testing.T) {
	for _, u := range []string{"https://hooks.example/SECRET%zz", "hooks.example/SECRET-TOKEN", "ftp://hooks.example/SECRET-TOKEN"} {
		err := New().Send(context.Background(), u, Payload{Event: "job_end"})
		if err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Errorf("%s: %v", u, err)
		}
	}
}
