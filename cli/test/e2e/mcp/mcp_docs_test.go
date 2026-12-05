package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/MuteJester/fernsicht/cli/test/harness"
)

// The docs name every tool the server really lists, and the plugin
// ships no MCP server (Claude Code uses the CLI and the skill).
func TestMCPDocsMatchTools(t *testing.T) {
	root := RepoRoot
	c := NewMCPClient(t, JobsDir(t))
	tools, _ := c.Call("tools/list", `{}`)["tools"].([]any)
	if len(tools) == 0 {
		t.Fatal("no tools listed")
	}
	cli, err := os.ReadFile(filepath.Join(root, "cli", "docs", "cli.md"))
	if err != nil {
		t.Fatal(err)
	}
	doc := string(cli)
	i := strings.Index(doc, "## `fernsicht mcp`")
	if i < 0 {
		t.Fatal("cli.md has no `fernsicht mcp` section")
	}
	section := doc[i:]
	if j := strings.Index(section[3:], "\n## "); j >= 0 {
		section = section[:j+3]
	}
	for _, tl := range tools {
		name := tl.(map[string]any)["name"].(string)
		if !strings.Contains(section, "`"+name+"`") {
			t.Errorf("cli.md mcp section lacks `%s`", name)
		}
	}
	readme, _ := os.ReadFile(filepath.Join(root, "README.md"))
	for _, want := range []string{`"args": ["mcp"]`, "claude mcp add fernsicht -- fernsicht mcp"} {
		if !strings.Contains(string(readme), want) {
			t.Errorf("README lacks %q", want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "plugins", "fernsicht", ".mcp.json")); err == nil {
		t.Error("plugins/fernsicht/.mcp.json exists; the plugin is CLI-only")
	}
}
