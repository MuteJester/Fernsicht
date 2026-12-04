// Package mcp is a minimal Model Context Protocol server: tools only,
// over stdio, one JSON-RPC 2.0 message per line. It answers
// initialize, ping, tools/list and tools/call, honours
// notifications/cancelled, and runs tool calls concurrently.
package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// ProtocolVersions are the protocol revisions this server speaks,
// newest first. A client asking for one of them gets it; any other
// request is answered with the first.
var ProtocolVersions = []string{"2025-11-25", "2025-06-18", "2025-03-26", "2024-11-05"}

// maxLine bounds one incoming message.
const maxLine = 4 << 20

// Tool is one callable tool.
type Tool struct {
	Name, Description string
	InputSchema       json.RawMessage
	// Call runs the tool. Bad arguments are a Result with IsError,
	// not a protocol error.
	Call func(ctx context.Context, args json.RawMessage) Result
}

// Result is a tool's answer: one text block.
type Result struct {
	Text    string
	IsError bool
}

// Server serves Tools.
type Server struct {
	Name, Version, Instructions string
	Tools                       []Tool
	Log                         io.Writer // diagnostics; nil = discard
}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type session struct {
	s       *Server
	ctx     context.Context
	writeMu sync.Mutex
	out     io.Writer

	mu       sync.Mutex
	inflight map[string]context.CancelFunc
	wg       sync.WaitGroup
}

// Serve answers requests from in on out until in ends or ctx is done,
// then cancels calls still running, waits for them and returns nil. A
// read error other than EOF is returned.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ss := &session{s: s, ctx: ctx, out: out, inflight: map[string]context.CancelFunc{}}
	lines := make(chan []byte)
	readErr := make(chan error, 1)
	go func() {
		r := bufio.NewReaderSize(in, 64<<10)
		for {
			line, err := readLine(r)
			if len(line) > 0 {
				select {
				case lines <- line:
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				readErr <- err
				return
			}
		}
	}()
	var err error
loop:
	for {
		select {
		case line := <-lines:
			ss.handle(line)
		case e := <-readErr:
			if !errors.Is(e, io.EOF) {
				err = e
			}
			break loop
		case <-ctx.Done():
			break loop
		}
	}
	cancel()
	ss.wg.Wait()
	return err
}

// readLine reads one line without its newline, refusing lines over maxLine.
func readLine(r *bufio.Reader) ([]byte, error) {
	var buf []byte
	for {
		chunk, isPrefix, err := r.ReadLine()
		buf = append(buf, chunk...)
		if len(buf) > maxLine {
			for isPrefix && err == nil { // skip the rest of the line
				_, isPrefix, err = r.ReadLine()
			}
			return []byte("{oversized"), err
		}
		if err != nil || !isPrefix {
			return buf, err
		}
	}
}

func (ss *session) logf(format string, a ...any) {
	if ss.s.Log != nil {
		fmt.Fprintf(ss.s.Log, "[fernsicht] mcp: "+format+"\n", a...)
	}
}

func (ss *session) write(r response) {
	r.JSONRPC = "2.0"
	if r.ID == nil {
		r.ID = json.RawMessage("null")
	}
	b, err := json.Marshal(r)
	if err != nil {
		ss.logf("marshal: %v", err)
		return
	}
	ss.writeMu.Lock()
	defer ss.writeMu.Unlock()
	if _, err := ss.out.Write(append(b, '\n')); err != nil {
		ss.logf("write: %v", err)
	}
}

func (ss *session) fail(id json.RawMessage, code int, msg string) {
	ss.write(response{ID: id, Error: &rpcError{Code: code, Message: msg}})
}

func (ss *session) handle(line []byte) {
	trimmed := bytesTrimSpace(line)
	if len(trimmed) == 0 {
		return
	}
	if trimmed[0] == '[' {
		ss.fail(nil, -32600, "batches are not supported")
		return
	}
	var req request
	if err := json.Unmarshal(trimmed, &req); err != nil {
		ss.fail(nil, -32700, "parse error")
		return
	}
	isCall := len(req.ID) > 0 && string(req.ID) != "null"
	if !isCall {
		ss.notification(req)
		return
	}
	switch req.Method {
	case "initialize":
		ss.write(response{ID: req.ID, Result: ss.initialize(req.Params)})
	case "ping":
		ss.write(response{ID: req.ID, Result: struct{}{}})
	case "tools/list":
		ss.write(response{ID: req.ID, Result: ss.toolsList()})
	case "tools/call":
		ss.toolsCall(req)
	default:
		ss.fail(req.ID, -32601, "method not found: "+req.Method)
	}
}

func (ss *session) notification(req request) {
	if req.Method != "notifications/cancelled" {
		return
	}
	var p struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	if json.Unmarshal(req.Params, &p) != nil || len(p.RequestID) == 0 {
		return
	}
	ss.mu.Lock()
	cancel := ss.inflight[idKey(p.RequestID)]
	ss.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (ss *session) initialize(params json.RawMessage) any {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
	}
	_ = json.Unmarshal(params, &p)
	version := ProtocolVersions[0]
	for _, v := range ProtocolVersions {
		if v == p.ProtocolVersion {
			version = v
		}
	}
	res := map[string]any{
		"protocolVersion": version,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      map[string]string{"name": ss.s.Name, "version": ss.s.Version},
	}
	if ss.s.Instructions != "" {
		res["instructions"] = ss.s.Instructions
	}
	return res
}

type toolInfo struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

func (ss *session) toolsList() any {
	tools := make([]toolInfo, 0, len(ss.s.Tools))
	for _, t := range ss.s.Tools {
		tools = append(tools, toolInfo{t.Name, t.Description, t.InputSchema})
	}
	return map[string]any{"tools": tools}
}

type textContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func (ss *session) toolsCall(req request) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &p); err != nil {
		ss.fail(req.ID, -32602, "invalid params")
		return
	}
	var tool *Tool
	for i := range ss.s.Tools {
		if ss.s.Tools[i].Name == p.Name {
			tool = &ss.s.Tools[i]
		}
	}
	if tool == nil {
		ss.fail(req.ID, -32602, "unknown tool: "+p.Name)
		return
	}
	if len(p.Arguments) == 0 || string(p.Arguments) == "null" {
		p.Arguments = json.RawMessage("{}")
	}
	ctx, cancel := context.WithCancel(ss.ctx)
	key := idKey(req.ID)
	ss.mu.Lock()
	ss.inflight[key] = cancel
	ss.mu.Unlock()
	ss.wg.Add(1)
	go func() {
		defer ss.wg.Done()
		defer cancel()
		res := tool.Call(ctx, p.Arguments)
		ss.mu.Lock()
		delete(ss.inflight, key)
		ss.mu.Unlock()
		if ctx.Err() != nil {
			return // cancelled: the client no longer wants an answer
		}
		ss.write(response{ID: req.ID, Result: map[string]any{
			"content": []textContent{{"text", res.Text}},
			"isError": res.IsError,
		}})
	}()
}

// idKey normalizes a request id for the cancellation map.
func idKey(id json.RawMessage) string {
	var v any
	if json.Unmarshal(id, &v) != nil {
		return string(id)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func bytesTrimSpace(b []byte) []byte {
	for len(b) > 0 && (b[0] == ' ' || b[0] == '\t' || b[0] == '\r') {
		b = b[1:]
	}
	for len(b) > 0 && (b[len(b)-1] == ' ' || b[len(b)-1] == '\t' || b[len(b)-1] == '\r') {
		b = b[:len(b)-1]
	}
	return b
}
