package catalog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/MuteJester/fernsicht/cli/test/harness"
)

// surface collects every item, with its evidence.
func surface(t *testing.T) []Item {
	t.Helper()
	fish, _, code := harness.Run(t, "completion", "fish")
	if code != 0 {
		t.Fatalf("completion fish: exit %d", code)
	}
	items := commandItems(fish, commandHelps(t, fish))
	items = append(items, configItems()...)
	env, err := envItems()
	if err != nil {
		t.Fatal(err)
	}
	items = append(items, env...)

	c := harness.NewMCPClient(t, t.TempDir())
	defer c.Close()
	c.Call("initialize", `{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"catalog","version":"0"}}`)
	raw, _ := json.Marshal(c.Call("tools/list", `{}`)["tools"])
	var tools []mcpTool
	if err := json.Unmarshal(raw, &tools); err != nil || len(tools) == 0 {
		t.Fatalf("tools/list: %v (%s)", err, raw)
	}
	items = append(items, mcpItems(tools)...)

	corp, err := loadCorpus()
	if err != nil {
		t.Fatal(err)
	}
	for i := range items {
		corp.find(&items[i])
	}
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	return items
}

// commandHelps returns each command's --help text.
func commandHelps(t *testing.T, fish string) map[string]string {
	t.Helper()
	helps := map[string]string{}
	for _, m := range fishCmd.FindAllStringSubmatch(fish, -1) {
		if m[1] == "help" || m[1] == "version" {
			continue
		}
		out, errOut, _ := harness.Run(t, m[1], "--help")
		helps[m[1]] = out + errOut
	}
	return helps
}

// minItems guards against a catalog that checks nothing: if the way
// the surface is read breaks (a changed completion format, say), the
// counts drop and the test fails instead of passing on an empty list.
var minItems = map[string]int{
	"command": 18, "flag": 70, "subcommand": 8, "config": 20, "env": 12, "mcp-tool": 8, "mcp-arg": 20,
}

// TestEveryFeatureHasATest fails for a surface item no test uses,
// unless untested.txt lists it with a reason; and for stale or unknown
// entries in that list.
func TestEveryFeatureHasATest(t *testing.T) {
	items := surface(t)
	known, err := readList("untested.txt")
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	counts := map[string]int{}
	var missing []string
	for _, it := range items {
		ids[it.ID] = true
		counts[it.Kind]++
		_, listed := known[it.ID]
		switch {
		case len(it.Evidence) == 0 && !listed:
			missing = append(missing, it.ID)
		case len(it.Evidence) > 0 && listed:
			t.Errorf("%s is listed in untested.txt but %s now tests it: remove the line", it.ID, it.Evidence[0])
		}
	}
	for id := range known {
		if !ids[id] {
			t.Errorf("untested.txt lists %q, which is not part of the surface: remove the line", id)
		}
	}
	for kind, n := range minItems {
		if counts[kind] < n {
			t.Errorf("only %d %s items read from the program, want at least %d: has the way the surface is read broken?", counts[kind], kind, n)
		}
	}
	if len(missing) > 0 {
		t.Errorf("%d features have no test (write one, or list them in test/catalog/untested.txt with a reason):\n  %s",
			len(missing), strings.Join(missing, "\n  "))
	}
	writeReport(t, items, known)
}

// TestHelpMatchesCompletion: the flags a command's --help shows and
// the flags shell completion offers are the same set.
func TestHelpMatchesCompletion(t *testing.T) {
	fish, _, _ := harness.Run(t, "completion", "fish")
	byCmd := flagsByCommand(fish)
	helps := commandHelps(t, fish)
	if len(byCmd) < 10 || len(helps) < 15 {
		t.Fatalf("read flags of %d commands and help of %d: has the completion format changed?", len(byCmd), len(helps))
	}
	for cmd, help := range helps {
		comp := byCmd[cmd]
		got := helpFlags(help)
		for f := range comp {
			if !got[f] {
				t.Errorf("%s: completion offers -%s, --help does not mention it", cmd, f)
			}
		}
		for f := range got {
			if !comp[f] {
				t.Errorf("%s: --help mentions -%s, completion does not offer it", cmd, f)
			}
		}
	}
}

var behaviorLine = regexp.MustCompile(`^- (.+?) — (.+)$`)

// TestBehaviorsAreTested: every behavior in behaviors.md names tests
// that exist (or says UNTESTED with a reason).
func TestBehaviorsAreTested(t *testing.T) {
	b, err := os.ReadFile("behaviors.md")
	if err != nil {
		t.Fatal(err)
	}
	corp, err := loadCorpus()
	if err != nil {
		t.Fatal(err)
	}
	names := corp.testNames()
	n := 0
	for i, line := range strings.Split(string(b), "\n") {
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		m := behaviorLine.FindStringSubmatch(line)
		if m == nil {
			t.Errorf("behaviors.md:%d: want \"- behavior — TestA, TestB\": %q", i+1, line)
			continue
		}
		n++
		if strings.HasPrefix(m[2], "UNTESTED") {
			if !strings.Contains(m[2], "(") {
				t.Errorf("behaviors.md:%d: UNTESTED needs a reason in parentheses", i+1)
			}
			continue
		}
		for _, name := range strings.Split(m[2], ",") {
			name = strings.TrimSpace(name)
			if _, ok := names[name]; !ok {
				t.Errorf("behaviors.md:%d: %q names %s, which does not exist", i+1, m[1], name)
			}
		}
	}
	if n < 20 {
		t.Errorf("behaviors.md lists only %d behaviors", n)
	}
}

// writeReport writes the items as JSON to $FERNSICHT_CATALOG_REPORT,
// for the check runner's report.
func writeReport(t *testing.T, items []Item, known map[string]string) {
	path := os.Getenv("FERNSICHT_CATALOG_REPORT")
	if path == "" {
		return
	}
	type row struct {
		Item
		Untested string `json:"untested,omitempty"`
	}
	var rows []row
	for _, it := range items {
		rows = append(rows, row{it, known[it.ID]})
	}
	b, _ := json.MarshalIndent(rows, "", "  ")
	if err := os.WriteFile(filepath.Clean(path), b, 0o644); err != nil {
		t.Errorf("write report: %v", err)
	}
}
