// Package scenarios runs whole journeys through the built binary, the
// way an agent or a person uses fernsicht: several commands and
// features in one story, so a seam between them breaks a test even
// when every feature passes its own suite (test/e2e).
package scenarios

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/MuteJester/fernsicht/cli/internal/job"
	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

// An agent in Claude Code starts a long job with its intent; a second
// agent in Codex finds it, reads the card, leaves a note and follows
// it; the job fails, and the follower gets one message saying so.
func TestAgentHandoff(t *testing.T) {
	dir := JobsDir(t)
	msg := filepath.Join(t.TempDir(), "msg")
	gate := filepath.Join(t.TempDir(), "go") // the job waits for it, so it cannot end before the follow

	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "sess-a")
	_, errOut, code := RunIn(t, dir, "run", "-d", "--name", "train",
		"--goal", "fine-tune on the new split", "--expect", "about 3s",
		"--when-done", "compare with the baseline", "--",
		"sh", "-c", `echo "__fernsicht__ progress 1/4"; while [ ! -f `+gate+` ]; do sleep 0.1; done; echo "__fernsicht__ progress 3/4"; echo "ERROR: CUDA out of memory"; exit 2`)
	if code != 0 {
		t.Fatalf("start: %d %s", code, errOut)
	}
	os.Unsetenv("CLAUDECODE")
	os.Unsetenv("CLAUDE_CODE_SESSION_ID")

	t.Setenv("FERNSICHT_AGENT", "codex")
	brief, _, _ := RunIn(t, dir, "ls", "--brief")
	if !strings.Contains(brief, "train") || !strings.Contains(brief, "fine-tune on the new split") {
		t.Errorf("ls --brief does not show the job and its goal: %q", brief)
	}
	raw, _, code := RunIn(t, dir, "card", "train", "--json")
	var c map[string]any
	if code != 0 || json.Unmarshal([]byte(raw), &c) != nil {
		t.Fatalf("card --json: %d %q", code, raw)
	}
	cd, _ := c["card"].(map[string]any)
	if by, _ := cd["started_by"].(map[string]any); by["kind"] != "claude-code" || cd["goal"] != "fine-tune on the new split" {
		t.Errorf("card = %v", c["card"])
	}
	if _, errOut, code := RunIn(t, dir, "card", "train", "--goal", "hijack"); code == 0 {
		t.Errorf("a second agent edited the starter's card: %s", errOut)
	}
	if _, errOut, code := RunIn(t, dir, "note", "train", "I will rerun eval after this"); code != 0 {
		t.Fatalf("note: %d %s", code, errOut)
	}
	if out, errOut, code := RunIn(t, dir, "follow", "train", "--command", `printf "%s" "$FERNSICHT_MESSAGE" > `+msg); code != 0 {
		t.Fatalf("follow: %d %q %q", code, out, errOut)
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	out, _, code := RunIn(t, dir, "wait", "train", "--timeout", "60s")
	if code != 1 || !strings.Contains(out, "FAILED (exit 2)") || !strings.Contains(out, "CUDA out of memory") {
		t.Errorf("wait on a failed job: exit %d %q", code, out)
	}
	got := WaitFile(t, msg, 20*time.Second)
	for _, want := range []string{"job 1 (train) failed (exit 2)", "compare with the baseline"} {
		if !strings.Contains(got, want) {
			t.Errorf("follower message %q lacks %q", got, want)
		}
	}
	if errs, _, _ := RunIn(t, dir, "logs", "train", "--errors"); !strings.Contains(errs, "CUDA out of memory") {
		t.Errorf("logs --errors: %q", errs)
	}
	card, _, _ := RunIn(t, dir, "card", "train")
	if !strings.Contains(card, "I will rerun eval") || !strings.Contains(card, "codex") {
		t.Errorf("card lacks the signed note:\n%s", card)
	}
	// One message per follower, even after more reads.
	time.Sleep(time.Second)
	if again, _ := os.ReadFile(msg); string(again) != got {
		t.Errorf("follower message changed: %q", again)
	}
}

// A job prints a bar, then hangs with an idle CPU. wait --until
// stalled finds it, a stall alert runs, stop ends it with a reason,
// and the end alert follows.
func TestStuckJobFoundAndStopped(t *testing.T) {
	dir := JobsDir(t)
	events := filepath.Join(t.TempDir(), "events")
	conf := filepath.Join(t.TempDir(), "c.toml")
	body := fmt.Sprintf("[notify]\ncommand = 'echo \"$FERNSICHT_EVENT $FERNSICHT_JOB_STATE\" >> %s'\non = [\"stalled\", \"canceled\"]\nmin_duration = \"0s\"\n", events)
	if err := os.WriteFile(conf, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := RunIn(t, dir, "run", "-d", "--config", conf, "--name", "hang", "--stall-after", "2s", "--",
		"sh", "-c", `echo "__fernsicht__ progress 1/10"; echo "__fernsicht__ progress 2/10"; sleep 120`); code != 0 {
		t.Fatalf("start: %d %s", code, errOut)
	}
	out, errOut, code := RunIn(t, dir, "wait", "hang", "--until", "stalled", "--timeout", "60s")
	if code != 3 || !strings.Contains(out, "STALLED") {
		t.Fatalf("wait --until stalled (exit 3): %d %q %q", code, out, errOut)
	}
	if got := WaitFile(t, events, 20*time.Second); !strings.Contains(got, "stall running") {
		t.Errorf("stall alert: %q", got)
	}
	if _, errOut, code := RunIn(t, dir, "stop", "hang", "--config", conf, "--reason", "stuck at 20%"); code != 0 {
		t.Fatalf("stop: %d %s", code, errOut)
	}
	rec := WaitJob(t, dir, 1, 20*time.Second, "ended", Ended)
	if rec.State != job.StateCanceled {
		t.Errorf("state %s, want canceled", rec.State)
	}
	if card, _, _ := RunIn(t, dir, "card", "hang"); !strings.Contains(card, "stopped: stuck at 20%") {
		t.Errorf("card lacks the stop reason:\n%s", card)
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		b, _ := os.ReadFile(events)
		if strings.Contains(string(b), "end canceled") {
			if strings.Count(string(b), "stall") != 1 {
				t.Errorf("stall alerts: %q", b)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no end alert: %q", b)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// Many agents start jobs at the same moment: every job gets its own
// number, every one is recorded, and wait --all sees them end.
func TestManyJobsAtOnce(t *testing.T) {
	dir := JobsDir(t)
	const n = 12
	bin := Fernsicht(t)
	var wg sync.WaitGroup
	errs := make(chan string, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// Not RunIn: t.Fatal must not be called from a goroutine.
			cmd := exec.Command(bin, "run", "-d", "--name", fmt.Sprintf("j%d", i), "--", "sh", "-c", "sleep 1; echo done")
			cmd.Env = append(os.Environ(), "FERNSICHT_STATE_DIR="+dir)
			if out, err := cmd.CombinedOutput(); err != nil {
				errs <- fmt.Sprintf("%v: %s", err, out)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Errorf("run -d: %s", e)
	}
	ids := make([]string, n)
	for i := range ids {
		ids[i] = fmt.Sprint(i + 1)
	}
	if out, errOut, code := RunIn(t, dir, append(append([]string{"wait"}, ids...), "--all", "--timeout", "60s")...); code != 0 {
		t.Fatalf("wait --all: %d %q %q", code, out, errOut)
	}
	raw, _, _ := RunIn(t, dir, "ls", "--all", "--json")
	var recs []job.Record
	if err := json.Unmarshal([]byte(raw), &recs); err != nil {
		t.Fatalf("ls --json: %v", err)
	}
	names := map[string]bool{}
	for _, r := range recs {
		if r.State != job.StateSucceeded {
			t.Errorf("job %d %s", r.ID, r.State)
		}
		names[r.Name] = true
	}
	if len(recs) != n || len(names) != n {
		t.Errorf("%d jobs, %d names; want %d", len(recs), len(names), n)
	}
}

// An agent that only speaks MCP runs a job, waits, reads it and
// annotates it; the CLI sees the same job.
func TestMCPAgentSession(t *testing.T) {
	dir := JobsDir(t)
	c := NewMCPClient(t, dir)
	defer c.Close()
	c.Call("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"scenario","version":"0"}}`)
	text, isErr := c.Tool("run", `{"command":["sh","-c","echo step one; echo ERROR: disk full; exit 1"],"name":"mcpjob","goal":"check the disk"}`)
	if isErr || !strings.Contains(text, "job 1") {
		t.Fatalf("run: %v %q", isErr, text)
	}
	text, _ = c.Tool("wait", `{"jobs":["1"],"timeout_sec":60}`)
	if !strings.Contains(text, "FAILED") {
		t.Errorf("wait: %q", text)
	}
	if text, _ = c.Tool("logs", `{"job":"1","errors":true}`); !strings.Contains(text, "disk full") {
		t.Errorf("logs: %q", text)
	}
	if _, isErr = c.Tool("note", `{"job":"1","text":"retry with a bigger disk"}`); isErr {
		t.Error("note failed")
	}
	if text, _ = c.Tool("card", `{"job":"1"}`); !strings.Contains(text, "check the disk") || !strings.Contains(text, "retry with a bigger disk") {
		t.Errorf("card: %q", text)
	}
	if out, _, _ := RunIn(t, dir, "status", "mcpjob"); !strings.Contains(out, "FAILED") {
		t.Errorf("CLI status of the MCP job: %q", out)
	}
}

// A store in use for a month: old jobs are pruned at the next run, a
// flood of output is capped, and numbers keep counting up.
func TestStoreUpkeep(t *testing.T) {
	dir := JobsDir(t)
	conf := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(conf, []byte("[jobs]\nretention_days = 7\nlog_cap_mb = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := RunIn(t, dir, "run", "--config", conf, "--name", "old", "--", "true"); code != 0 {
		t.Fatalf("old: %s", errOut)
	}
	st, err := job.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	rec := ReadJob(t, dir, 1)
	old := time.Now().Add(-10 * 24 * time.Hour)
	rec.EndedAt, rec.StartedAt = &old, old.Add(-time.Minute)
	if err := st.Write(rec); err != nil {
		t.Fatal(err)
	}
	// 3 MB of numbered lines, then a last line.
	if _, errOut, code := RunIn(t, dir, "run", "--config", conf, "--name", "flood", "--quiet", "--",
		"sh", "-c", `i=0; while [ $i -lt 60000 ]; do echo "line $i padding padding padding padding"; i=$((i+1)); done; echo LAST-LINE`); code != 0 {
		t.Fatalf("flood: %s", errOut)
	}
	if _, err := os.Stat(st.JobDir(1)); !os.IsNotExist(err) {
		t.Errorf("job 1 (ended 10 days ago, retention 7) was not pruned: %v", err)
	}
	fi, err := os.Stat(filepath.Join(st.JobDir(2), "output.log"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > 1<<20+64<<10 {
		t.Errorf("output.log is %d bytes, cap 1 MB", fi.Size())
	}
	if tail, _, _ := RunIn(t, dir, "logs", "flood", "--tail", "1"); !strings.Contains(tail, "LAST-LINE") {
		t.Errorf("capped log lost its last line: %q", tail)
	}
	if _, _, code := RunIn(t, dir, "run", "--config", conf, "--", "true"); code != 0 {
		t.Fatal("third run")
	}
	if _, err := os.Stat(st.JobDir(3)); err != nil {
		t.Errorf("third job is not number 3: %v", err)
	}
}
