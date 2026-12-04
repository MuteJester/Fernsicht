package integration

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mcpClient drives `fernsicht mcp` over its stdio. Every stdout line
// must be a JSON object: anything else would break a real client.
type mcpClient struct {
	t      *testing.T
	cmd    *exec.Cmd
	in     io.WriteCloser
	lines  chan map[string]any
	nextID int
}

func newMCPClient(t *testing.T, state string) *mcpClient {
	t.Helper()
	return newMCPClientEnv(t, "", append(os.Environ(), "FERNSICHT_STATE_DIR="+state))
}

// newMCPClientEnv starts the server in dir ("" = this directory) with
// exactly env.
func newMCPClientEnv(t *testing.T, dir string, env []string) *mcpClient {
	t.Helper()
	cmd := exec.Command(fernsicht(t), "mcp")
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	c := &mcpClient{t: t, cmd: cmd, in: in, lines: make(chan map[string]any, 64), nextID: 100}
	go func() {
		r := bufio.NewReader(out)
		for {
			line, err := r.ReadBytes('\n')
			if len(line) > 0 {
				var m map[string]any
				if json.Unmarshal(line, &m) != nil {
					t.Errorf("non-JSON line on stdout: %q", line)
				} else {
					c.lines <- m
				}
			}
			if err != nil {
				close(c.lines)
				return
			}
		}
	}()
	t.Cleanup(func() { c.close() })
	c.call("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"itest","version":"1"}}`)
	c.notify("notifications/initialized", `{}`)
	return c
}

func (c *mcpClient) send(line string) {
	c.t.Helper()
	if _, err := io.WriteString(c.in, line+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

func (c *mcpClient) notify(method, params string) {
	c.send(fmt.Sprintf(`{"jsonrpc":"2.0","method":%q,"params":%s}`, method, params))
}

// await reads responses until the one with id arrives; it returns the
// ids of the others it saw on the way.
func (c *mcpClient) await(id int, timeout time.Duration) (map[string]any, []float64) {
	c.t.Helper()
	var others []float64
	deadline := time.After(timeout)
	for {
		select {
		case m, ok := <-c.lines:
			if !ok {
				c.t.Fatalf("server closed stdout waiting for id %d", id)
			}
			if m["id"] == float64(id) {
				return m, others
			}
			f, _ := m["id"].(float64)
			others = append(others, f)
		case <-deadline:
			c.t.Fatalf("no response to id %d within %v", id, timeout)
		}
	}
}

func (c *mcpClient) callID(id int, method, params string) {
	c.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, id, method, params))
}

func (c *mcpClient) call(method, params string) map[string]any {
	c.t.Helper()
	c.nextID++
	c.callID(c.nextID, method, params)
	m, _ := c.await(c.nextID, 60*time.Second)
	if m["error"] != nil {
		c.t.Fatalf("%s: %v", method, m["error"])
	}
	return m["result"].(map[string]any)
}

// tool calls a tool and returns its text and isError.
func (c *mcpClient) tool(name, args string) (string, bool) {
	c.t.Helper()
	r := c.call("tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, name, args))
	text := r["content"].([]any)[0].(map[string]any)["text"].(string)
	return text, r["isError"] == true
}

func (c *mcpClient) close() {
	if c.in == nil {
		return
	}
	c.in.Close()
	c.in = nil
	done := make(chan error, 1)
	go func() { done <- c.cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			c.t.Errorf("mcp server exit: %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = c.cmd.Process.Kill()
		c.t.Error("mcp server did not exit after stdin closed")
	}
}

func TestMCPJobLifecycle(t *testing.T) {
	state, work := jobsDir(t), t.TempDir()
	c := newMCPClient(t, state)
	if text, isErr := c.tool("run", fmt.Sprintf(`{"command":["sh","-c","echo hi; sleep 1; echo done-marker"],"name":"mcpjob","cwd":%q}`, work)); isErr {
		t.Fatalf("run: %s", text)
	}
	if text, isErr := c.tool("wait", `{"jobs":["mcpjob"],"timeout_sec":30}`); isErr || !strings.Contains(text, "exit 0: succeeded") {
		t.Fatalf("wait: %v %s", isErr, text)
	}
	if text, _ := c.tool("status", `{"job":"mcpjob"}`); !strings.Contains(text, "succeeded") {
		t.Errorf("status: %s", text)
	}
	if text, _ := c.tool("logs", `{"job":"mcpjob"}`); !strings.Contains(text, "done-marker") {
		t.Errorf("logs: %s", text)
	}
	if text, _ := c.tool("list", `{}`); !strings.Contains(text, "mcpjob") {
		t.Errorf("list: %s", text)
	}
	out, _, _ := runIn(t, state, "status", "mcpjob", "--json")
	var rec struct{ Cwd string }
	if err := json.Unmarshal([]byte(out), &rec); err != nil || rec.Cwd != work {
		t.Errorf("job cwd = %q (%v), want %q", rec.Cwd, err, work)
	}
}

func TestMCPFailedJobIsNotToolError(t *testing.T) {
	c := newMCPClient(t, jobsDir(t))
	if text, isErr := c.tool("run", `{"command":["sh","-c","sleep 2; exit 3"],"name":"bad"}`); isErr {
		t.Fatalf("run: %s", text)
	}
	if text, isErr := c.tool("wait", `{"jobs":["bad"],"timeout_sec":30}`); isErr || !strings.Contains(text, "exit 1: failed") {
		t.Errorf("wait: %v %s", isErr, text)
	}
	if text, isErr := c.tool("status", `{"job":"nosuchjob"}`); !isErr {
		t.Errorf("unknown job not a tool error: %s", text)
	}
}

func TestMCPWaitTimeoutAndCancel(t *testing.T) {
	c := newMCPClient(t, jobsDir(t))
	if text, isErr := c.tool("run", `{"command":["sleep","30"],"name":"slow"}`); isErr {
		t.Fatalf("run: %s", text)
	}
	if text, _ := c.tool("wait", `{"jobs":["slow"],"timeout_sec":1}`); !strings.Contains(text, "exit 4: still running at the timeout; call wait again") {
		t.Errorf("wait timeout: %s", text)
	}
	c.callID(50, "tools/call", `{"name":"wait","arguments":{"jobs":["slow"],"timeout_sec":60}}`)
	time.Sleep(300 * time.Millisecond)
	c.notify("notifications/cancelled", `{"requestId":50}`)
	c.callID(51, "ping", `{}`)
	if _, others := c.await(51, 2*time.Second); len(others) != 0 {
		t.Errorf("responses before the ping's: %v", others)
	}
	if text, isErr := c.tool("stop", `{"job":"slow"}`); isErr {
		t.Errorf("stop: %s", text)
	}
}

func TestMCPJobOutlivesServer(t *testing.T) {
	state := jobsDir(t)
	c := newMCPClient(t, state)
	if text, isErr := c.tool("run", `{"command":["sh","-c","sleep 2; echo late-marker"],"name":"outlive"}`); isErr {
		t.Fatalf("run: %s", text)
	}
	c.close()
	if _, errOut, code := runIn(t, state, "wait", "outlive", "--timeout", "20s"); code != 0 {
		t.Fatalf("wait exit %d: %s", code, errOut)
	}
	if out, _, _ := runIn(t, state, "logs", "outlive"); !strings.Contains(out, "late-marker") {
		t.Errorf("logs: %q", out)
	}
}

// A run in flight when the client goes away still starts its job: a
// half-started job (record written, no supervisor) helps nobody.
func TestMCPRunCompletesWhenClientLeaves(t *testing.T) {
	state := jobsDir(t)
	c := newMCPClient(t, state)
	c.callID(60, "tools/call", `{"name":"run","arguments":{"command":["sh","-c","sleep 1; echo left-marker"],"name":"leaver"}}`)
	c.close()
	if _, errOut, code := runIn(t, state, "wait", "leaver", "--timeout", "20s"); code != 0 {
		t.Fatalf("wait exit %d: %s", code, errOut)
	}
	if out, _, _ := runIn(t, state, "logs", "leaver"); !strings.Contains(out, "left-marker") {
		t.Errorf("logs: %q", out)
	}
}

// With no FERNSICHT_STATE_DIR, a project config's state_dir must not
// split jobs between two stores: a job started there through run is
// found by status.
func TestMCPProjectStateDirSeesItsJobs(t *testing.T) {
	fernsicht(t)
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
	c := newMCPClientEnv(t, home, env)
	if text, isErr := c.tool("run", fmt.Sprintf(`{"command":["sh","-c","sleep 1"],"name":"p","cwd":%q}`, proj)); isErr {
		t.Fatalf("run: %s", text)
	}
	if text, isErr := c.tool("status", `{"job":"p"}`); isErr {
		t.Errorf("status after run: %s", text)
	}
	if text, isErr := c.tool("wait", `{"jobs":["p"],"timeout_sec":20}`); isErr || !strings.Contains(text, "exit 0: succeeded") {
		t.Errorf("wait: %s", text)
	}
}

func TestMCPCardAndNote(t *testing.T) {
	state := jobsDir(t)
	c := newMCPClient(t, state)
	if text, isErr := c.tool("run", `{"command":["sleep","30"],"name":"mc","goal":"try the card"}`); isErr {
		t.Fatalf("run: %s", text)
	}
	t.Cleanup(func() { runIn(t, state, "stop", "mc") })
	if text, isErr := c.tool("note", `{"job":"mc","text":"--looks fine"}`); isErr {
		t.Fatalf("note: %s", text)
	}
	text, isErr := c.tool("card", `{"job":"mc"}`)
	if isErr || !strings.Contains(text, "goal:      try the card") || !strings.Contains(text, "started by mcp") || !strings.Contains(text, " mcp: --looks fine") {
		t.Errorf("card: %v\n%s", isErr, text)
	}

	env := append(os.Environ(), "FERNSICHT_STATE_DIR="+state, "CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=abcdef1234")
	c2 := newMCPClientEnv(t, "", env)
	if text, isErr := c2.tool("note", `{"job":"mc","text":"second"}`); isErr {
		t.Fatalf("note: %s", text)
	}
	if text, _ := c2.tool("card", `{"job":"mc","goal":"hijack"}`); !strings.Contains(text, "leave a note instead") {
		t.Errorf("edit by another: %s", text)
	}
	if text, _ := c2.tool("card", `{"job":"mc"}`); !strings.Contains(text, "claude-code abcdef12 via mcp: second") {
		t.Errorf("card: %s", text)
	}
}
