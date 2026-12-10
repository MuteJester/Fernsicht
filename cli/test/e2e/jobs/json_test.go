package jobs

import (
	"encoding/json"
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestLogsJSON(t *testing.T) {
	dir := JobsDir(t)
	RunIn(t, dir, "run", "--", "sh", "-c", `echo one; echo "ValueError: boom"; echo three; exit 1`)
	out, errOut, code := RunIn(t, dir, "logs", "1", "--json", "--tail", "2")
	if code != 0 {
		t.Fatalf("exit %d %s", code, errOut)
	}
	var got struct {
		Job   int `json:"job"`
		Lines []struct {
			Line int    `json:"line"`
			Text string `json:"text"`
		} `json:"lines"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	if got.Job != 1 || len(got.Lines) != 2 || got.Lines[0].Line != 2 || got.Lines[1].Text != "three" {
		t.Errorf("logs --json: %+v", got)
	}
	out, _, _ = RunIn(t, dir, "logs", "1", "--json", "--errors")
	var errs struct {
		Errors []struct {
			Line int    `json:"line"`
			Text string `json:"text"`
		} `json:"errors"`
	}
	if err := json.Unmarshal([]byte(out), &errs); err != nil || len(errs.Errors) != 1 || errs.Errors[0].Line != 2 || !strings.Contains(errs.Errors[0].Text, "boom") {
		t.Errorf("logs --json --errors: %v %s", err, out)
	}
}

func TestWatchJSON(t *testing.T) {
	dir := JobsDir(t)
	RunIn(t, dir, "run", "--name", "w", "--", "sh", "-c",
		`echo "__fernsicht__ start \"phase 1\""; for i in $(seq 1 4); do echo "__fernsicht__ progress $i/4"; done; echo "ValueError: x"; exit 3`)
	out, _, code := RunIn(t, dir, "watch", "1", "--json", "--every", "50")
	if code != 1 {
		t.Errorf("exit %d", code)
	}
	var events []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		var ev struct {
			Job      int     `json:"job"`
			Event    string  `json:"event"`
			T        string  `json:"t"`
			Message  string  `json:"message"`
			Percent  *int    `json:"percent"`
			State    string  `json:"state"`
			ExitCode *int    `json:"exit_code"`
			Name     *string `json:"name"`
		}
		if err := json.Unmarshal([]byte(l), &ev); err != nil {
			t.Fatalf("line %q: %v", l, err)
		}
		if ev.Job != 1 || ev.T == "" || ev.Message == "" {
			t.Errorf("line %q", l)
		}
		if ev.Event == "end" && (ev.State != "failed" || ev.ExitCode == nil || *ev.ExitCode != 3) {
			t.Errorf("end %q", l)
		}
		if ev.Event == "start" && (ev.Name == nil || *ev.Name != "w") {
			t.Errorf("start without the job's name %q", l)
		}
		if ev.Event == "progress" && ev.Percent == nil {
			t.Errorf("progress without percent %q", l)
		}
		events = append(events, ev.Event)
	}
	if got := strings.Join(events, ","); got != "start,task_start,progress,progress,error,end" { // events.jsonl names
		t.Errorf("events %s\n%s", got, out)
	}
}

func TestFollowJSON(t *testing.T) {
	dir := JobsDir(t)
	StartSleeper(t, dir)
	out, _, code := RunIn(t, dir, "follow", "1", "--json", "--command", "true")
	var f struct {
		Job       int    `json:"job"`
		Name      string `json:"name"`
		Following bool   `json:"following"`
		Route     string `json:"route"`
		Until     string `json:"until"`
		State     string `json:"state"`
		Message   string `json:"message"`
	}
	if err := json.Unmarshal([]byte(out), &f); err != nil || code != 0 || !f.Following || f.Route != "command" || f.Until != "done" || f.Name != "sl" || f.State != "running" {
		t.Errorf("follow --json: %d %v %s", code, err, out)
	}
	RunIn(t, dir, "run", "--name", "quick", "--", "true")
	out, _, code = RunIn(t, dir, "follow", "quick", "--json", "--command", "true")
	f = struct {
		Job       int    `json:"job"`
		Name      string `json:"name"`
		Following bool   `json:"following"`
		Route     string `json:"route"`
		Until     string `json:"until"`
		State     string `json:"state"`
		Message   string `json:"message"`
	}{}
	if err := json.Unmarshal([]byte(out), &f); err != nil || code != 0 || f.Following || f.State != "succeeded" || !strings.Contains(f.Message, "nothing to follow") {
		t.Errorf("follow --json of an ended job: %v %s", err, out)
	}
	// The blocking form: the message and wait's exit code.
	out, _, code = RunIn(t, dir, "follow", "quick", "--json")
	var b struct {
		Job     int    `json:"job"`
		Code    *int   `json:"code"`
		Met     *bool  `json:"met"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(out), &b); err != nil || code != 0 || b.Code == nil || *b.Code != 0 || b.Met == nil || !*b.Met || b.Message == "" {
		t.Errorf("blocking follow --json: %v %s", err, out)
	}
}
