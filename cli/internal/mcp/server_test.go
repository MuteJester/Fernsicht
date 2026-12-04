package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// conn is a client end of a running Serve.
type conn struct {
	t     *testing.T
	in    *io.PipeWriter
	out   *bufio.Reader
	done  chan error
	lines chan map[string]any
}

func start(t *testing.T, s *Server) *conn {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &conn{t: t, in: inW, out: bufio.NewReader(outR), done: make(chan error, 1), lines: make(chan map[string]any, 64)}
	go func() {
		c.done <- s.Serve(context.Background(), inR, outW)
		outW.Close()
	}()
	go func() {
		for {
			line, err := c.out.ReadBytes('\n')
			if err != nil {
				close(c.lines)
				return
			}
			var m map[string]any
			if err := json.Unmarshal(line, &m); err != nil {
				t.Errorf("non-JSON line on stdout: %q", line)
				continue
			}
			c.lines <- m
		}
	}()
	t.Cleanup(func() { c.in.Close() })
	return c
}

func (c *conn) send(line string) {
	c.t.Helper()
	if _, err := io.WriteString(c.in, line+"\n"); err != nil {
		c.t.Fatal(err)
	}
}

func (c *conn) next() map[string]any {
	c.t.Helper()
	select {
	case m, ok := <-c.lines:
		if !ok {
			c.t.Fatal("server closed its output")
		}
		return m
	case <-time.After(3 * time.Second):
		c.t.Fatal("no response within 3s")
	}
	return nil
}

func (c *conn) call(id int, method, params string) map[string]any {
	c.t.Helper()
	if params == "" {
		params = "{}"
	}
	c.send(`{"jsonrpc":"2.0","id":` + itoa(id) + `,"method":"` + method + `","params":` + params + `}`)
	return c.next()
}

func itoa(i int) string { b, _ := json.Marshal(i); return string(b) }

func result(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	r, ok := m["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result in %v", m)
	}
	return r
}

func errCode(m map[string]any) float64 {
	e, _ := m["error"].(map[string]any)
	c, _ := e["code"].(float64)
	return c
}

func testServer(tools ...Tool) *Server {
	return &Server{Name: "fernsicht", Version: "1.2.3", Instructions: "use it well", Tools: tools}
}

func echoTool() Tool {
	return Tool{Name: "echo", Description: "echo", InputSchema: json.RawMessage(`{"type":"object"}`),
		Call: func(_ context.Context, args json.RawMessage) Result { return Result{Text: string(args)} }}
}

func boomTool() Tool {
	return Tool{Name: "boom", Description: "fails", InputSchema: json.RawMessage(`{"type":"object"}`),
		Call: func(context.Context, json.RawMessage) Result { return Result{Text: "bad", IsError: true} }}
}

// blockTool waits for its context and counts the cancellations it saw.
func blockTool(cancelled *atomic.Int32) Tool {
	return Tool{Name: "block", Description: "blocks", InputSchema: json.RawMessage(`{"type":"object"}`),
		Call: func(ctx context.Context, _ json.RawMessage) Result {
			<-ctx.Done()
			cancelled.Add(1)
			return Result{Text: "cancelled"}
		}}
}

func TestInitializeNegotiates(t *testing.T) {
	c := start(t, testServer())
	r := result(t, c.call(1, "initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}`))
	if r["protocolVersion"] != "2025-06-18" {
		t.Errorf("version = %v", r["protocolVersion"])
	}
	if _, ok := r["capabilities"].(map[string]any)["tools"].(map[string]any); !ok {
		t.Errorf("capabilities = %v", r["capabilities"])
	}
	if si := r["serverInfo"].(map[string]any); si["name"] != "fernsicht" || si["version"] != "1.2.3" {
		t.Errorf("serverInfo = %v", si)
	}
	if r["instructions"] != "use it well" {
		t.Errorf("instructions = %v", r["instructions"])
	}
	r = result(t, c.call(2, "initialize", `{"protocolVersion":"1999-01-01"}`))
	if r["protocolVersion"] != "2025-11-25" {
		t.Errorf("unknown version answered with %v", r["protocolVersion"])
	}
}

func TestToolsListAndCall(t *testing.T) {
	c := start(t, testServer(echoTool(), boomTool()))
	tools, _ := result(t, c.call(1, "tools/list", ""))["tools"].([]any)
	if len(tools) != 2 {
		t.Fatalf("tools = %v", tools)
	}
	for i, want := range []string{"echo", "boom"} {
		tl := tools[i].(map[string]any)
		if tl["name"] != want || tl["inputSchema"].(map[string]any)["type"] != "object" {
			t.Errorf("tool %d = %v", i, tl)
		}
	}
	r := result(t, c.call(2, "tools/call", `{"name":"echo","arguments":{"x":1}}`))
	content := r["content"].([]any)[0].(map[string]any)
	if content["type"] != "text" || !strings.Contains(content["text"].(string), `"x":1`) || r["isError"] != false {
		t.Errorf("echo result = %v", r)
	}
	if r := result(t, c.call(3, "tools/call", `{"name":"boom","arguments":{}}`)); r["isError"] != true {
		t.Errorf("boom result = %v", r)
	}
}

func TestProtocolErrors(t *testing.T) {
	c := start(t, testServer(echoTool()))
	m := c.call(1, "tools/call", `{"name":"nope"}`)
	if errCode(m) != -32602 || !strings.Contains(m["error"].(map[string]any)["message"].(string), "unknown tool: nope") {
		t.Errorf("unknown tool: %v", m)
	}
	if m := c.call(7, "foo/bar", ""); errCode(m) != -32601 || m["id"] != float64(7) {
		t.Errorf("unknown method: %v", m)
	}
	c.send(`{not json`)
	if m := c.next(); errCode(m) != -32700 || m["id"] != nil {
		t.Errorf("parse error: %v", m)
	}
	c.send(`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`)
	if m := c.next(); errCode(m) != -32600 {
		t.Errorf("batch: %v", m)
	}
	if r := result(t, c.call(9, "ping", "")); len(r) != 0 {
		t.Errorf("ping: %v", r)
	}
}

func TestNotificationsGetNoResponse(t *testing.T) {
	c := start(t, testServer())
	c.send(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if m := c.call(2, "ping", ""); m["id"] != float64(2) {
		t.Errorf("first response = %v", m)
	}
}

func TestCancelledCallStops(t *testing.T) {
	var cancelled atomic.Int32
	c := start(t, testServer(blockTool(&cancelled)))
	c.send(`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"block","arguments":{}}}`)
	time.Sleep(100 * time.Millisecond)
	c.send(`{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":5,"reason":"user"}}`)
	deadline := time.Now().Add(time.Second)
	for cancelled.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if cancelled.Load() == 0 {
		t.Fatal("tool not cancelled within 1s")
	}
	time.Sleep(100 * time.Millisecond)
	if m := c.call(6, "ping", ""); m["id"] != float64(6) {
		t.Fatalf("got %v before the ping's answer", m)
	}
	c.in.Close()
	for m := range c.lines {
		t.Errorf("response after close: %v", m)
	}
}

func TestSlowCallDoesNotBlock(t *testing.T) {
	var cancelled atomic.Int32
	c := start(t, testServer(blockTool(&cancelled)))
	c.send(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"block","arguments":{}}}`)
	start := time.Now()
	if m := c.call(2, "ping", ""); m["id"] != float64(2) || time.Since(start) > time.Second {
		t.Errorf("ping answer %v after %v", m, time.Since(start))
	}
}

func TestEOFCancelsAndReturns(t *testing.T) {
	var cancelled atomic.Int32
	c := start(t, testServer(blockTool(&cancelled)))
	c.send(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"block","arguments":{}}}`)
	time.Sleep(100 * time.Millisecond)
	c.in.Close()
	select {
	case err := <-c.done:
		if err != nil {
			t.Errorf("Serve = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not return after EOF")
	}
	if cancelled.Load() != 1 {
		t.Error("in-flight call was not cancelled")
	}
}
