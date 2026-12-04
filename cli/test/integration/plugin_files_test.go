package integration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MuteJester/fernsicht/cli/internal/agents"
)

// repoRoot is the repository root, three levels up from this package.
var repoRoot = filepath.Join("..", "..", "..")

func readJSON(t *testing.T, rel string, v any) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot, rel))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
}

func TestPluginFiles(t *testing.T) {
	var market struct {
		Name    string `json:"name"`
		Owner   struct{ Name string } `json:"owner"`
		Plugins []struct {
			Name, Source, Description string
		} `json:"plugins"`
	}
	readJSON(t, ".claude-plugin/marketplace.json", &market)
	if market.Name == "" || market.Owner.Name == "" || len(market.Plugins) != 1 {
		t.Fatalf("marketplace: %+v", market)
	}
	entry := market.Plugins[0]
	if !strings.HasPrefix(entry.Source, "./") || entry.Description == "" {
		t.Errorf("plugin entry: %+v", entry)
	}

	var plugin struct{ Name, Description, License string }
	readJSON(t, filepath.Join(entry.Source, ".claude-plugin", "plugin.json"), &plugin)
	if plugin.Name != entry.Name || plugin.Description == "" || plugin.License != "Apache-2.0" {
		t.Errorf("plugin.json %+v vs entry %q", plugin, entry.Name)
	}

	var hooks struct {
		Hooks map[string][]struct {
			Matcher string
			Hooks   []struct {
				Type, Command string
				Timeout       int
			}
		} `json:"hooks"`
	}
	readJSON(t, filepath.Join(entry.Source, "hooks", "hooks.json"), &hooks)
	ss := hooks.Hooks["SessionStart"]
	if len(ss) != 1 || len(ss[0].Hooks) != 1 {
		t.Fatalf("SessionStart hooks: %+v", hooks)
	}
	h := ss[0].Hooks[0]
	if h.Type != "command" || !strings.Contains(h.Command, "fernsicht ls --brief --mark-seen") ||
		!strings.HasSuffix(h.Command, "|| true") || h.Timeout <= 0 || h.Timeout > 30 {
		t.Errorf("hook: %+v", h)
	}
	if !strings.Contains(h.Command, `--cwd "${CLAUDE_PROJECT_DIR:-}"`) {
		t.Errorf("hook must scope to the project: %s", h.Command)
	}
	for _, m := range []string{"startup", "resume", "clear", "compact"} {
		if !strings.Contains(ss[0].Matcher, m) {
			t.Errorf("matcher %q lacks %s", ss[0].Matcher, m)
		}
	}

	b, err := os.ReadFile(filepath.Join(repoRoot, entry.Source, "skills", "long-jobs", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	skill := string(b)
	parts := strings.SplitN(skill, "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		t.Fatalf("SKILL.md needs YAML frontmatter")
	}
	var desc string
	for _, l := range strings.Split(parts[1], "\n") {
		if strings.HasPrefix(l, "description:") {
			desc = strings.TrimSpace(strings.TrimPrefix(l, "description:"))
		}
	}
	if desc == "" {
		t.Errorf("SKILL.md frontmatter lacks a description")
	}
	if i, j := strings.Index(skill, "--digest"), strings.Index(skill, "watch"); i < 0 || j < 0 || i > j {
		t.Errorf("SKILL.md must present run --digest before watch")
	}
	for _, want := range []string{"fernsicht run --digest", "background command", "fernsicht run -d", "fernsicht wait", "never poll", "fernsicht watch", "fernsicht ls", "--timeout 100s", "background"} {
		if !strings.Contains(strings.ToLower(skill), want) {
			t.Errorf("SKILL.md lacks %q", want)
		}
	}
	// Alerts are the human's: the skill names --notify and tells agents
	// never to set them up.
	if !strings.Contains(skill, "--notify") || !strings.Contains(skill, "Never run `fernsicht notify setup`") {
		t.Errorf("SKILL.md must mention --notify and say never to run notify setup")
	}
	for _, ln := range strings.Split(skill, "\n") {
		if strings.Contains(ln, "notify setup") && !strings.Contains(ln, "Never run `fernsicht notify setup`") {
			t.Errorf("SKILL.md suggests notify setup: %q", ln)
		}
	}
	if n := strings.Count(parts[2], "\n"); n > 60 {
		t.Errorf("skill body is %d lines; keep it short", n)
	}
	// The skill and the AGENTS.md snippet must agree on the wait exit codes.
	for _, code := range []string{"0 succeeded", "1 failed", "3 stalled"} {
		if !strings.Contains(skill, code) || !strings.Contains(agents.Snippet(), code) {
			t.Errorf("exit code text %q missing from the skill or the snippet", code)
		}
	}
}
