package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestMCPArgv(t *testing.T) {
	ok := []struct {
		tool, args string
		argv       []string
		dir        string
	}{
		{"run", `{"command":["python","t.py","--x"],"name":"train","notify":true}`,
			[]string{"run", "-d", "--name", "train", "--notify", "--", "python", "t.py", "--x"}, ""},
		{"run", `{"command":["ls"],"cwd":"/tmp"}`, []string{"run", "-d", "--", "ls"}, "/tmp"},
		{"wait", `{"jobs":["a","3"],"until":"progress:0.5"}`,
			[]string{"wait", "a", "3", "--until", "progress:0.5", "--timeout", "50s"}, ""},
		{"wait", `{"jobs":["a"],"timeout_sec":9999}`, []string{"wait", "a", "--timeout", "55s"}, ""},
		{"logs", `{"job":"a"}`, []string{"logs", "a", "--tail", "50"}, ""},
		{"logs", `{"job":"a","tail":5,"errors":true,"grep":"E\\d"}`,
			[]string{"logs", "a", "--tail", "5", "--errors", "--grep", `E\d`}, ""},
		{"list", `{"all":true}`, []string{"ls", "--all"}, ""},
		{"list", `{}`, []string{"ls"}, ""},
		{"status", `{"job":"last"}`, []string{"status", "last"}, ""},
		{"stop", `{"job":"7"}`, []string{"stop", "7"}, ""},
		{"run", `{"command":["ls"],"goal":"g","expect":"e","when_done":"w"}`,
			[]string{"run", "-d", "--goal", "g", "--expect", "e", "--when-done", "w", "--", "ls"}, ""},
		{"card", `{"job":"4"}`, []string{"card", "4"}, ""},
		{"card", `{"job":"4","goal":"new goal"}`, []string{"card", "4", "--goal", "new goal"}, ""},
		{"note", `{"job":"4","text":"baseline is runs/exp2"}`, []string{"note", "4", "--", "baseline is runs/exp2"}, ""},
	}
	for _, c := range ok {
		argv, dir, err := toolArgv(c.tool, json.RawMessage(c.args))
		if err != nil || !reflect.DeepEqual(argv, c.argv) || dir != c.dir {
			t.Errorf("%s %s: got %q %q %v, want %q %q", c.tool, c.args, argv, dir, err, c.argv, c.dir)
		}
	}
	bad := []struct{ tool, args string }{
		{"status", `{"job":"-all"}`},
		{"status", `{"job":"--state-dir=/x"}`},
		{"status", `{"job":"../x"}`},
		{"status", `{"job":""}`},
		{"status", `{"job":"` + strings.Repeat("a", 65) + `"}`},
		{"run", `{"command":[]}`},
		{"run", `{"command":["x"],"cwd":"rel/dir"}`},
		{"run", `{"command":["x"],"name":"-n"}`},
		{"wait", `{"jobs":[]}`},
		{"wait", `{"jobs":["-x"]}`},
		{"status", `{}`},
		{"status", `{"job":3}`},
		{"logs", `{"job":"a","tail":0}`},
		{"stop", `"just a string"`},
	}
	for _, c := range bad {
		if argv, _, err := toolArgv(c.tool, json.RawMessage(c.args)); err == nil {
			t.Errorf("%s %s: no error, argv %q", c.tool, c.args, argv)
		}
	}
}

func TestCapOutput(t *testing.T) {
	in := strings.Repeat("line\n", 10000)
	got := capOutput(in, 16384)
	if len(got) > 16384 || !strings.HasPrefix(got, "[") ||
		!strings.Contains(got, "bytes cut; use logs with grep or tail]\n") || !strings.HasSuffix(got, "line\n") {
		t.Fatalf("len %d, head %q", len(got), got[:60])
	}
	body := got[strings.Index(got, "]\n")+2:]
	if !strings.HasPrefix(body, "line\n") {
		t.Errorf("kept part does not start at a line: %q", body[:10])
	}
	if s := "short\n"; capOutput(s, 16384) != s {
		t.Error("short output changed")
	}
}

func TestWaitNote(t *testing.T) {
	for code, want := range map[int]string{
		0:  "exit 0: succeeded",
		1:  "exit 1: failed",
		3:  "exit 3: stalled (running, no progress)",
		4:  "exit 4: still running at the timeout; call wait again",
		64: "exit 64",
	} {
		if got := waitNote(code); got != want {
			t.Errorf("waitNote(%d) = %q", code, got)
		}
	}
}

func TestToolsListSmall(t *testing.T) {
	tools := mcpTools("x", "")
	var names []string
	for _, tl := range tools {
		names = append(names, tl.Name)
		var schema map[string]any
		if err := json.Unmarshal(tl.InputSchema, &schema); err != nil || schema["type"] != "object" {
			t.Errorf("%s schema: %v %v", tl.Name, err, schema)
		}
	}
	if strings.Join(names, ",") != "run,list,status,wait,logs,stop,rm,card,note" {
		t.Errorf("tools = %v", names)
	}
	type info struct {
		Name, Description string
		InputSchema       json.RawMessage `json:"inputSchema"`
	}
	var list []info
	for _, tl := range tools {
		list = append(list, info{tl.Name, tl.Description, tl.InputSchema})
	}
	b, _ := json.Marshal(map[string]any{"tools": list})
	if len(b) > 3600 {
		t.Errorf("tools/list is %d bytes, budget 3600", len(b))
	}
}

// Every command the server runs uses the one store the server resolved
// at startup, so a job run from a project with its own state_dir is
// still found by status, wait and the rest.
func TestWithStateDir(t *testing.T) {
	got := withStateDir([]string{"run", "-d", "--", "ls"}, "/s")
	if want := []string{"run", "--state-dir", "/s", "-d", "--", "ls"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	if got := withStateDir([]string{"ls"}, ""); !reflect.DeepEqual(got, []string{"ls"}) {
		t.Errorf("empty dir: %q", got)
	}
}

// A GUI client often starts the server in the filesystem root; a run
// without cwd then goes to the home directory instead.
func TestDefaultRunDir(t *testing.T) {
	for _, c := range []struct{ cwd, want string }{
		{"/", "/home/u"},
		{"", "/home/u"},
		{"/work/proj", "/work/proj"},
	} {
		if got := defaultRunDir(c.cwd, "/home/u"); got != c.want {
			t.Errorf("defaultRunDir(%q) = %q, want %q", c.cwd, got, c.want)
		}
	}
}
