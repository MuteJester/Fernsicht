package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestMCPJobLifecycle(t *testing.T) {
	state, work := JobsDir(t), t.TempDir()
	c := NewMCPClient(t, state)
	if text, isErr := c.Tool("run", fmt.Sprintf(`{"command":["sh","-c","echo hi; sleep 1; echo done-marker"],"name":"mcpjob","cwd":%q}`, work)); isErr {
		t.Fatalf("run: %s", text)
	}
	if text, isErr := c.Tool("wait", `{"jobs":["mcpjob"],"timeout_sec":30}`); isErr || !strings.Contains(text, "exit 0: succeeded") {
		t.Fatalf("wait: %v %s", isErr, text)
	}
	if text, _ := c.Tool("status", `{"job":"mcpjob"}`); !strings.Contains(text, "succeeded") {
		t.Errorf("status: %s", text)
	}
	if text, _ := c.Tool("logs", `{"job":"mcpjob"}`); !strings.Contains(text, "done-marker") {
		t.Errorf("logs: %s", text)
	}
	if text, _ := c.Tool("list", `{}`); !strings.Contains(text, "mcpjob") {
		t.Errorf("list: %s", text)
	}
	out, _, _ := RunIn(t, state, "status", "mcpjob", "--json")
	var rec struct{ Cwd string }
	err := json.Unmarshal([]byte(out), &rec)
	// macOS temp dirs are behind a symlink (/var -> /private/var).
	want, _ := filepath.EvalSymlinks(work)
	got, _ := filepath.EvalSymlinks(rec.Cwd)
	if err != nil || got != want {
		t.Errorf("job cwd = %q (%v), want %q", rec.Cwd, err, work)
	}
}

func TestMCPFailedJobIsNotToolError(t *testing.T) {
	c := NewMCPClient(t, JobsDir(t))
	if text, isErr := c.Tool("run", `{"command":["sh","-c","sleep 2; exit 3"],"name":"bad"}`); isErr {
		t.Fatalf("run: %s", text)
	}
	if text, isErr := c.Tool("wait", `{"jobs":["bad"],"timeout_sec":30}`); isErr || !strings.Contains(text, "exit 1: failed") {
		t.Errorf("wait: %v %s", isErr, text)
	}
	// A job that fails inside run's start-up window is a result too.
	if text, isErr := c.Tool("run", `{"command":["false"],"name":"quick"}`); isErr || !strings.Contains(text, "FAILED (exit 1)") {
		t.Errorf("run of a quickly failing job: %v %s", isErr, text)
	}
	if text, isErr := c.Tool("status", `{"job":"nosuchjob"}`); !isErr {
		t.Errorf("unknown job not a tool error: %s", text)
	}
}

func TestMCPWaitTimeoutAndCancel(t *testing.T) {
	c := NewMCPClient(t, JobsDir(t))
	if text, isErr := c.Tool("run", `{"command":["sleep","30"],"name":"slow"}`); isErr {
		t.Fatalf("run: %s", text)
	}
	if text, _ := c.Tool("wait", `{"jobs":["slow"],"timeout_sec":1}`); !strings.Contains(text, "exit 4: still running at the timeout; call wait again") {
		t.Errorf("wait timeout: %s", text)
	}
	c.CallID(50, "tools/call", `{"name":"wait","arguments":{"jobs":["slow"],"timeout_sec":60}}`)
	time.Sleep(300 * time.Millisecond)
	c.Notify("notifications/cancelled", `{"requestId":50}`)
	c.CallID(51, "ping", `{}`)
	if _, others := c.Await(51, 2*time.Second); len(others) != 0 {
		t.Errorf("responses before the ping's: %v", others)
	}
	if text, isErr := c.Tool("stop", `{"job":"slow"}`); isErr {
		t.Errorf("stop: %s", text)
	}
}

func TestMCPJobOutlivesServer(t *testing.T) {
	state := JobsDir(t)
	c := NewMCPClient(t, state)
	if text, isErr := c.Tool("run", `{"command":["sh","-c","sleep 2; echo late-marker"],"name":"outlive"}`); isErr {
		t.Fatalf("run: %s", text)
	}
	c.Close()
	if _, errOut, code := RunIn(t, state, "wait", "outlive", "--timeout", "20s"); code != 0 {
		t.Fatalf("wait exit %d: %s", code, errOut)
	}
	if out, _, _ := RunIn(t, state, "logs", "outlive"); !strings.Contains(out, "late-marker") {
		t.Errorf("logs: %q", out)
	}
}

// A run in flight when the client goes away still starts its job: a
// half-started job (record written, no supervisor) helps nobody.
func TestMCPRunCompletesWhenClientLeaves(t *testing.T) {
	state := JobsDir(t)
	c := NewMCPClient(t, state)
	c.CallID(60, "tools/call", `{"name":"run","arguments":{"command":["sh","-c","sleep 1; echo left-marker"],"name":"leaver"}}`)
	c.Close()
	if _, errOut, code := RunIn(t, state, "wait", "leaver", "--timeout", "20s"); code != 0 {
		t.Fatalf("wait exit %d: %s", code, errOut)
	}
	if out, _, _ := RunIn(t, state, "logs", "leaver"); !strings.Contains(out, "left-marker") {
		t.Errorf("logs: %q", out)
	}
}

// With no FERNSICHT_STATE_DIR, a project config's state_dir must not
// split jobs between two stores: a job started there through run is
// found by status.
func TestMCPProjectStateDirSeesItsJobs(t *testing.T) {
	Fernsicht(t)
	home, proj, other := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(proj, ".fernsicht.toml"),
		[]byte("[jobs]\nstate_dir = \""+other+"\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "FERNSICHT_STATE_DIR=") && !strings.HasPrefix(kv, "HOME=") && !strings.HasPrefix(kv, "XDG_STATE_HOME=") {
			env = append(env, kv)
		}
	}
	env = append(env, "HOME="+home, "XDG_STATE_HOME="+filepath.Join(home, "state"))
	c := NewMCPClientEnv(t, home, env)
	if text, isErr := c.Tool("run", fmt.Sprintf(`{"command":["sh","-c","sleep 1"],"name":"p","cwd":%q}`, proj)); isErr {
		t.Fatalf("run: %s", text)
	}
	if text, isErr := c.Tool("status", `{"job":"p"}`); isErr {
		t.Errorf("status after run: %s", text)
	}
	if text, isErr := c.Tool("wait", `{"jobs":["p"],"timeout_sec":20}`); isErr || !strings.Contains(text, "exit 0: succeeded") {
		t.Errorf("wait: %s", text)
	}
}

func TestMCPCardAndNote(t *testing.T) {
	state := JobsDir(t)
	c := NewMCPClient(t, state)
	if text, isErr := c.Tool("run", `{"command":["sleep","30"],"name":"mc","goal":"try the card"}`); isErr {
		t.Fatalf("run: %s", text)
	}
	t.Cleanup(func() { RunIn(t, state, "stop", "mc") })
	if text, isErr := c.Tool("note", `{"job":"mc","text":"--looks fine"}`); isErr {
		t.Fatalf("note: %s", text)
	}
	text, isErr := c.Tool("card", `{"job":"mc"}`)
	if isErr || !strings.Contains(text, "goal:      try the card") || !strings.Contains(text, "started by mcp") || !strings.Contains(text, " mcp: --looks fine") {
		t.Errorf("card: %v\n%s", isErr, text)
	}

	env := append(os.Environ(), "FERNSICHT_STATE_DIR="+state, "CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=abcdef1234")
	c2 := NewMCPClientEnv(t, "", env)
	if text, isErr := c2.Tool("note", `{"job":"mc","text":"second"}`); isErr {
		t.Fatalf("note: %s", text)
	}
	if text, _ := c2.Tool("card", `{"job":"mc","goal":"hijack"}`); !strings.Contains(text, "leave a note instead") {
		t.Errorf("edit by another: %s", text)
	}
	if text, _ := c2.Tool("card", `{"job":"mc"}`); !strings.Contains(text, "claude-code abcdef12 via mcp: second") {
		t.Errorf("card: %s", text)
	}
	if text, isErr := c.Tool("card", `{"job":"1","expect":"loss under 0.3","when_done":"ping the team"}`); isErr {
		t.Errorf("card expect/when_done: %s", text)
	}
	if text, _ := c.Tool("card", `{"job":"1"}`); !strings.Contains(text, "loss under 0.3") || !strings.Contains(text, "ping the team") {
		t.Errorf("card after edit: %s", text)
	}
}

func TestMCPRmStopsAndRemoves(t *testing.T) {
	state := JobsDir(t)
	c := NewMCPClient(t, state)
	if text, isErr := c.Tool("run", `{"command":["sleep","30"],"name":"gone"}`); isErr {
		t.Fatalf("run: %s", text)
	}
	text, isErr := c.Tool("rm", `{"job":"gone"}`)
	if isErr || !strings.Contains(text, `removed job 1 "gone" (stopped it first)`) {
		t.Fatalf("rm: %v %s", isErr, text)
	}
	if text, isErr := c.Tool("status", `{"job":"1"}`); !isErr {
		t.Errorf("status after rm: %s", text)
	}
	if text, isErr := c.Tool("rm", `{}`); !isErr {
		t.Errorf("rm without job: %s", text)
	}
}
