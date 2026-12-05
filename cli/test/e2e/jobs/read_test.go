package jobs

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestLsShowsRunningAndNew(t *testing.T) {
	dir := JobsDir(t)
	if _, e, code := RunIn(t, dir, "run", "-d", "--name", "sleeper", "--", "sleep", "30"); code != 0 {
		t.Fatalf("run -d: %d %s", code, e)
	}
	if _, _, code := RunIn(t, dir, "run", "--", "false"); code != 1 {
		t.Fatalf("false exit %d", code)
	}
	out, _, code := RunIn(t, dir, "ls")
	if code != 0 {
		t.Fatalf("ls exit %d", code)
	}
	for _, col := range []string{"ID", "NAME", "STATE", "PROGRESS", "ETA", "AGE", "sleeper"} {
		if !strings.Contains(out, col) {
			t.Errorf("ls output missing %q:\n%s", col, out)
		}
	}
	if strings.Count(out, "(unseen)") != 1 || !strings.Contains(out, "failed (unseen)") {
		t.Errorf("want exactly the failed job marked unseen:\n%s", out)
	}
	// ls must not mark seen.
	out, _, _ = RunIn(t, dir, "ls")
	if !strings.Contains(out, "(unseen)") {
		t.Errorf("ls marked job seen:\n%s", out)
	}
	if _, _, code := RunIn(t, dir, "status", "2"); code != 0 {
		t.Fatalf("status exit %d", code)
	}
	out, _, _ = RunIn(t, dir, "ls")
	if strings.Contains(out, "(unseen)") {
		t.Errorf("(unseen) still shown after status:\n%s", out)
	}
	if !strings.Contains(out, "failed") {
		t.Errorf("seen job should still be listed (ended <24h):\n%s", out)
	}
}

func TestLsEmpty(t *testing.T) {
	dir := JobsDir(t)
	out, _, code := RunIn(t, dir, "ls")
	if code != 0 || strings.TrimSpace(out) != "no jobs" {
		t.Fatalf("exit %d out %q", code, out)
	}
}

func TestLsJSONIsValid(t *testing.T) {
	dir := JobsDir(t)
	RunIn(t, dir, "run", "--", "true")
	out, _, code := RunIn(t, dir, "ls", "--json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	var recs []map[string]any
	if err := json.Unmarshal([]byte(out), &recs); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	if len(recs) != 1 || recs[0]["state"] != "succeeded" {
		t.Errorf("unexpected %v", recs)
	}
}

func TestStatusUnknownJob(t *testing.T) {
	dir := JobsDir(t)
	_, errOut, code := RunIn(t, dir, "status", "99")
	if code != 64 || !strings.Contains(errOut, `no job "99"`) {
		t.Fatalf("exit %d stderr %q", code, errOut)
	}
}

func TestStatusJSONHasSpecFields(t *testing.T) {
	dir := JobsDir(t)
	RunIn(t, dir, "run", "--", "sh", "-c", "echo hi")
	out, _, code := RunIn(t, dir, "status", "1", "--json")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, out)
	}
	for _, k := range []string{"schema", "id", "state", "progress", "exit", "errors", "tail", "log_path", "stalled", "elapsed_sec"} {
		if _, ok := m[k]; !ok {
			t.Errorf("missing key %q", k)
		}
	}
}

func TestStatusPrintsDigest(t *testing.T) {
	dir := JobsDir(t)
	RunIn(t, dir, "run", "--", "sh", "-c", "exit 2")
	out, _, code := RunIn(t, dir, "status", "last")
	if code != 0 || !strings.Contains(out, "FAILED") {
		t.Fatalf("exit %d out %q", code, out)
	}
}

func TestLogsTailGrepErrors(t *testing.T) {
	dir := JobsDir(t)
	script := `i=1; while [ $i -le 100 ]; do if [ $i -eq 70 ]; then echo "ValueError: x"; else echo "line $i"; fi; i=$((i+1)); done`
	RunIn(t, dir, "run", "--", "sh", "-c", script)

	out, _, code := RunIn(t, dir, "logs", "1", "--tail", "5")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	want := ""
	for i := 96; i <= 100; i++ {
		want += fmt.Sprintf("%d: line %d\n", i, i)
	}
	if out != want {
		t.Errorf("tail:\n%q\nwant\n%q", out, want)
	}
	out, _, _ = RunIn(t, dir, "logs", "1", "--grep", "Value")
	if strings.TrimSpace(out) != "70: ValueError: x" {
		t.Errorf("grep: %q", out)
	}
	out, _, _ = RunIn(t, dir, "logs", "1", "--errors")
	if !strings.Contains(out, "70: ValueError: x") {
		t.Errorf("errors: %q", out)
	}
	out, _, _ = RunIn(t, dir, "logs", "1", "--all")
	if n := strings.Count(out, "\n"); n != 100 {
		t.Errorf("--all gave %d lines", n)
	}
	_, errOut, code := RunIn(t, dir, "logs", "1", "--grep", "(")
	if code != 64 {
		t.Errorf("bad grep: exit %d stderr %q", code, errOut)
	}
	_, errOut, code = RunIn(t, dir, "logs", "42")
	if code != 64 || !strings.Contains(errOut, `no job "42"`) {
		t.Errorf("unknown: exit %d %q", code, errOut)
	}
}

// seen and stop_requested mirror the marker files in every JSON surface.
func TestJSONMirrorsSeenAndStopMarkers(t *testing.T) {
	dir := JobsDir(t)
	RunIn(t, dir, "run", "--", "true")
	field := func(args ...string) map[string]any {
		t.Helper()
		out, errOut, _ := RunIn(t, dir, args...)
		var m map[string]any
		if err := json.Unmarshal([]byte(out), &m); err != nil {
			t.Fatalf("%v: invalid json: %v\n%s%s", args, err, out, errOut)
		}
		return m
	}
	if m := field("status", "1", "--json"); m["seen"] != false {
		t.Errorf("first status: seen=%v, want false (nothing has shown it yet)", m["seen"])
	}
	if m := field("status", "1", "--json"); m["seen"] != true {
		t.Errorf("status after a terminal status: seen=%v, want true", m["seen"])
	}
	out, _, _ := RunIn(t, dir, "ls", "--json")
	var recs []map[string]any
	if err := json.Unmarshal([]byte(out), &recs); err != nil || len(recs) != 1 || recs[0]["seen"] != true {
		t.Errorf("ls --json seen: %v %s", err, out)
	}
	if m := field("wait", "1", "--json"); m["jobs"].([]any)[0].(map[string]any)["seen"] != true {
		t.Errorf("wait --json seen: %v", m)
	}

	if _, e, code := RunIn(t, dir, "run", "-d", "--", "sleep", "30"); code != 0 {
		t.Fatalf("run -d: %d %s", code, e)
	}
	if m := field("status", "2", "--json"); m["stop_requested"] != false {
		t.Errorf("stop_requested=%v before stop", m["stop_requested"])
	}
	RunIn(t, dir, "stop", "2")
	if m := field("status", "2", "--json"); m["stop_requested"] != true || m["state"] != "canceled" {
		t.Errorf("after stop: stop_requested=%v state=%v", m["stop_requested"], m["state"])
	}
}
