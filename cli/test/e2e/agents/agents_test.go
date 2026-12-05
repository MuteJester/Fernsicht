package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

func TestAgentsSnippet(t *testing.T) {
	dir := JobsDir(t)
	out, _, code := RunIn(t, dir, "agents", "snippet")
	if code != 0 || !strings.Contains(out, "fernsicht wait") || !strings.Contains(out, "<!-- fernsicht:start -->") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
}

func TestAgentsInstall(t *testing.T) {
	dir := JobsDir(t)
	p := filepath.Join(dir, "AGENTS.md")
	out, _, code := RunIn(t, dir, "agents", "install", "--file", p)
	if code != 0 || !strings.Contains(out, "added the fernsicht block to "+p) {
		t.Fatalf("exit %d out %q", code, out)
	}
	snip, _, _ := RunIn(t, dir, "agents", "snippet")
	b, err := os.ReadFile(p)
	if err != nil || string(b) != snip {
		t.Fatalf("file = %q err %v", b, err)
	}
	out, _, code = RunIn(t, dir, "agents", "install", "--file", p)
	if code != 0 || !strings.Contains(out, p+" already up to date") {
		t.Fatalf("second run: exit %d out %q", code, out)
	}
	os.WriteFile(p, []byte(strings.Replace(snip, "fernsicht ls", "my edit", 1)), 0o644)
	out, _, code = RunIn(t, dir, "agents", "install", "--file", p)
	if code != 0 || !strings.Contains(out, "replaced the fernsicht block in "+p+" (edits inside the markers are not kept)") {
		t.Fatalf("edited block: exit %d out %q", code, out)
	}
}

func TestAgentsUsage(t *testing.T) {
	dir := JobsDir(t)
	if _, _, code := RunIn(t, dir, "agents"); code != 64 {
		t.Errorf("bare agents: exit %d, want 64", code)
	}
	if _, _, code := RunIn(t, dir, "agents", "frobnicate"); code != 64 {
		t.Errorf("unknown subcommand: exit %d, want 64", code)
	}
}
