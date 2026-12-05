package harness

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"testing"
	"time"
)

// MCPClient drives `fernsicht mcp` over its stdio. Every stdout line
// must be a JSON object: anything else would break a real client.
type MCPClient struct {
	T      *testing.T
	Cmd    *exec.Cmd
	In     io.WriteCloser
	Lines  chan map[string]any
	NextID int
}

func NewMCPClient(t *testing.T, state string) *MCPClient {
	t.Helper()
	return NewMCPClientEnv(t, "", append(os.Environ(), "FERNSICHT_STATE_DIR="+state))
}

// NewMCPClientEnv starts the server in dir ("" = this directory) with
// exactly env.
func NewMCPClientEnv(t *testing.T, dir string, env []string) *MCPClient {
	t.Helper()
	cmd := exec.Command(Fernsicht(t), "mcp")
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
	c := &MCPClient{T: t, Cmd: cmd, In: in, Lines: make(chan map[string]any, 64), NextID: 100}
	go func() {
		r := bufio.NewReader(out)
		for {
			line, err := r.ReadBytes('\n')
			if len(line) > 0 {
				var m map[string]any
				if json.Unmarshal(line, &m) != nil {
					t.Errorf("non-JSON line on stdout: %q", line)
				} else {
					c.Lines <- m
				}
			}
			if err != nil {
				close(c.Lines)
				return
			}
		}
	}()
	t.Cleanup(func() { c.Close() })
	c.Call("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"itest","version":"1"}}`)
	c.Notify("notifications/initialized", `{}`)
	return c
}

func (c *MCPClient) Send(line string) {
	c.T.Helper()
	if _, err := io.WriteString(c.In, line+"\n"); err != nil {
		c.T.Fatal(err)
	}
}

func (c *MCPClient) Notify(method, params string) {
	c.Send(fmt.Sprintf(`{"jsonrpc":"2.0","method":%q,"params":%s}`, method, params))
}

// Await reads responses until the one with id arrives; it returns the
// ids of the others it saw on the way.
func (c *MCPClient) Await(id int, timeout time.Duration) (map[string]any, []float64) {
	c.T.Helper()
	var others []float64
	deadline := time.After(timeout)
	for {
		select {
		case m, ok := <-c.Lines:
			if !ok {
				c.T.Fatalf("server closed stdout waiting for id %d", id)
			}
			if m["id"] == float64(id) {
				return m, others
			}
			f, _ := m["id"].(float64)
			others = append(others, f)
		case <-deadline:
			c.T.Fatalf("no response to id %d within %v", id, timeout)
		}
	}
}

func (c *MCPClient) CallID(id int, method, params string) {
	c.Send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, id, method, params))
}

func (c *MCPClient) Call(method, params string) map[string]any {
	c.T.Helper()
	c.NextID++
	c.CallID(c.NextID, method, params)
	m, _ := c.Await(c.NextID, 60*time.Second)
	if m["error"] != nil {
		c.T.Fatalf("%s: %v", method, m["error"])
	}
	return m["result"].(map[string]any)
}

// Tool calls a Tool and returns its text and isError.
func (c *MCPClient) Tool(name, args string) (string, bool) {
	c.T.Helper()
	r := c.Call("tools/call", fmt.Sprintf(`{"name":%q,"arguments":%s}`, name, args))
	text := r["content"].([]any)[0].(map[string]any)["text"].(string)
	return text, r["isError"] == true
}

func (c *MCPClient) Close() {
	if c.In == nil {
		return
	}
	c.In.Close()
	c.In = nil
	done := make(chan error, 1)
	go func() { done <- c.Cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			c.T.Errorf("mcp server exit: %v", err)
		}
	case <-time.After(10 * time.Second):
		_ = c.Cmd.Process.Kill()
		c.T.Error("mcp server did not exit after stdin closed")
	}
}
