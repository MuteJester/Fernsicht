// Package catalog checks that every user-facing feature of fernsicht
// has a test. The surface is read from the program itself, so a new
// command, flag, config key, MCP tool or environment variable cannot
// arrive without one:
//
//   - commands, subcommands and flags: `fernsicht completion fish`,
//     cross-checked against each command's --help;
//   - config keys: the toml tags of the config file struct;
//   - MCP tools and their arguments: tools/list of `fernsicht mcp`;
//   - environment variables: FERNSICHT_* names in the program's code.
//
// Evidence is a test file that uses the item (a flag spelled out, a
// key set in a config, a tool called). Items with no test yet are
// listed, with a reason, in untested.txt; behaviors that a surface
// cannot express (stall rules, lost detection, ...) are mapped to
// their tests in behaviors.md.
package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/MuteJester/fernsicht/cli/internal/cfg"
	"github.com/MuteJester/fernsicht/cli/test/harness"
)

// Item is one piece of the user-facing surface.
type Item struct {
	ID       string   `json:"id"`       // e.g. "flag run --goal"
	Kind     string   `json:"kind"`     // command, subcommand, flag, config, mcp-tool, mcp-arg, env
	Patterns []string `json:"-"`        // regexes; one match in a test file is evidence
	All      bool     `json:"-"`        // every pattern must match the same file
	Scope    string   `json:"-"`        // only test files under this path (relative to cli/) count; "" = all
	Evidence []string `json:"evidence"` // test files that use it
}

var (
	fishCmd  = regexp.MustCompile(`-n '__fish_use_subcommand' -a '([a-z-]+)'`)
	fishFlag = regexp.MustCompile(`-n '__fish_seen_subcommand_from ([a-z-]+)' -(l|s) ([a-z-]+)`)
	fishSub  = regexp.MustCompile(`-n '__fish_seen_subcommand_from ([a-z-]+)' -a '([a-z ]+)'`)
	helpFlag = regexp.MustCompile(`(?:^|[\s,\[(|])--?([a-z][a-z-]*)\b`)
)

// subcommands the completion script does not list.
var extraSubs = map[string][]string{
	"agents": {"snippet", "install"},
	"notify": {"setup", "test"},
}

func q(s string) string { return regexp.QuoteMeta(s) }

// commandItems reads commands, subcommands and flags from the fish
// completion script.
func commandItems(fish string) []Item {
	var items []Item
	for _, m := range fishCmd.FindAllStringSubmatch(fish, -1) {
		c := m[1]
		if c == "help" || c == "version" {
			items = append(items, Item{ID: "command " + c, Kind: "command",
				Patterns: []string{`"` + c + `"`, `"--` + c + `"`}, Scope: "test/e2e"})
			continue
		}
		items = append(items, Item{ID: "command " + c, Kind: "command",
			Patterns: []string{`"` + q(c) + `"`}, Scope: "test/e2e"})
	}
	for _, m := range fishFlag.FindAllStringSubmatch(fish, -1) {
		c, dash, f := m[1], "--", m[3]
		if m[2] == "s" {
			dash = "-"
		}
		items = append(items, Item{ID: "flag " + c + " " + dash + f, Kind: "flag",
			Patterns: []string{`["\s]` + q(dash+f) + `["=\s]`}})
	}
	for _, m := range fishSub.FindAllStringSubmatch(fish, -1) {
		for _, s := range strings.Fields(m[2]) {
			items = append(items, subItem(m[1], s))
		}
	}
	for c, subs := range extraSubs {
		for _, s := range subs {
			items = append(items, subItem(c, s))
		}
	}
	return items
}

// subItem: a test file that names the command (or calls its helper,
// e.g. NotifyCmd) and the subcommand.
func subItem(c, s string) Item {
	helper := strings.ToUpper(c[:1]) + c[1:] + `Cmd\(`
	return Item{ID: "subcommand " + c + " " + s, Kind: "subcommand", All: true, Scope: "test/e2e",
		Patterns: []string{`"` + q(c) + `"|` + helper, `"` + q(s) + `"`}}
}

// sectionHelpers are harness helpers that write a config section.
var sectionHelpers = map[string]string{"notify": `|NotifyConfig\(|NtfyConfig\(`}

// flagsByCommand maps each command to the flags the completion offers.
func flagsByCommand(fish string) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, m := range fishFlag.FindAllStringSubmatch(fish, -1) {
		if out[m[1]] == nil {
			out[m[1]] = map[string]bool{}
		}
		out[m[1]][m[3]] = true
	}
	return out
}

// helpFlags returns the flag names a command's --help mentions.
func helpFlags(help string) map[string]bool {
	out := map[string]bool{}
	for _, m := range helpFlag.FindAllStringSubmatch(help, -1) {
		out[m[1]] = true
	}
	delete(out, "help")
	delete(out, "h")
	return out
}

// configItems reads config keys from the toml tags of cfg.File.
func configItems() []Item {
	var items []Item
	var walk func(t reflect.Type, prefix, section string)
	walk = func(t reflect.Type, prefix, section string) {
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			tag := strings.Split(f.Tag.Get("toml"), ",")[0]
			if tag == "" || tag == "-" {
				continue
			}
			ft := f.Type
			if ft.Kind() == reflect.Slice && ft.Elem().Kind() == reflect.Struct {
				walk(ft.Elem(), prefix+tag+"[].", `\[\[`+q(prefix+tag)+`\]\]`)
				continue
			}
			if ft.Kind() == reflect.Struct {
				walk(ft, prefix+tag+".", `\[`+q(prefix+tag)+`\]`+sectionHelpers[tag])
				continue
			}
			// The key, set in a TOML text that also has its section.
			items = append(items, Item{ID: "config " + prefix + tag, Kind: "config", All: true,
				Patterns: []string{section, "(?:^|\\n|\\\\n|[\\s\"`])" + q(tag) + `\s*=\s*\S`}})
		}
	}
	walk(reflect.TypeOf(cfg.File{}), "", "")
	return items
}

var envName = regexp.MustCompile(`"(FERNSICHT_[A-Z_]+)"`)

var envDocName = regexp.MustCompile(`\b(FERNSICHT_[A-Z][A-Z_]*[A-Z])\b`)

// userDocs are the documents whose FERNSICHT_* names are promises.
var userDocs = []string{"README.md", "cli/README.md", "cli/docs/cli.md", "docs/job-format.md", "plugins/fernsicht/skills/long-jobs/SKILL.md"}

// envItems reads FERNSICHT_* names from the program's non-test code
// and from the user docs.
func envItems() ([]Item, error) {
	seen := map[string]bool{}
	for _, d := range userDocs {
		b, err := os.ReadFile(filepath.Join(harness.RepoRoot, d))
		if err != nil {
			return nil, err
		}
		for _, m := range envDocName.FindAllStringSubmatch(string(b), -1) {
			seen[m[1]] = true
		}
	}
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(harness.CLIRoot, dir), func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for _, m := range envName.FindAllStringSubmatch(string(b), -1) {
				seen[m[1]] = true
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	var items []Item
	for n := range seen {
		items = append(items, Item{ID: "env " + n, Kind: "env", Patterns: []string{`\b` + q(n) + `\b`}})
	}
	return items, nil
}

// mcpItems turns tools/list into items: each tool and each argument.
func mcpItems(tools []mcpTool) []Item {
	var items []Item
	for _, t := range tools {
		items = append(items, Item{ID: "mcp-tool " + t.Name, Kind: "mcp-tool",
			Patterns: []string{`"` + q(t.Name) + `"`}, Scope: "mcp"})
		var args []string
		for a := range t.InputSchema.Properties {
			args = append(args, a)
		}
		sort.Strings(args)
		for _, a := range args {
			items = append(items, Item{ID: "mcp-arg " + t.Name + "." + a, Kind: "mcp-arg",
				Patterns: []string{`"` + q(a) + `"\s*:`}, Scope: "mcp"})
		}
	}
	return items
}

type mcpTool struct {
	Name        string `json:"name"`
	InputSchema struct {
		Properties map[string]any `json:"properties"`
	} `json:"inputSchema"`
}

// corpus is every test source in the repository: Go tests under cli/
// (except this package) and the Python tests.
type corpus map[string]string // path relative to the repo root -> text

func loadCorpus() (corpus, error) {
	c := corpus{}
	self := filepath.Join(harness.CLIRoot, "test", "catalog")
	add := func(root string, keep func(string) bool) error {
		return filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if p == self || d.Name() == "__pycache__" || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			if !keep(p) {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(harness.RepoRoot, p)
			c[filepath.ToSlash(rel)] = string(b)
			return nil
		})
	}
	if err := add(harness.CLIRoot, func(p string) bool {
		return strings.HasSuffix(p, "_test.go") || (strings.Contains(p, string(filepath.Separator)+"test"+string(filepath.Separator)) && strings.HasSuffix(p, ".py"))
	}); err != nil {
		return nil, err
	}
	py := filepath.Join(harness.RepoRoot, "publishers", "python", "tests")
	if _, err := os.Stat(py); err == nil {
		if err := add(py, func(p string) bool { return strings.HasSuffix(p, ".py") }); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// find fills it.Evidence from the corpus.
func (c corpus) find(it *Item) {
	res := make([]*regexp.Regexp, len(it.Patterns))
	for i, p := range it.Patterns {
		res[i] = regexp.MustCompile(p)
	}
	for path, text := range c {
		if it.Scope != "" && !strings.Contains(path, it.Scope) {
			continue
		}
		hits := 0
		for _, re := range res {
			if re.MatchString(text) {
				hits++
			}
		}
		if (it.All && hits == len(res)) || (!it.All && hits > 0) {
			it.Evidence = append(it.Evidence, path)
		}
	}
	sort.Strings(it.Evidence)
}

// testNames returns every test function name in the corpus: Go
// TestXxx/FuzzXxx and Python test_xxx.
func (c corpus) testNames() map[string]string {
	goTest := regexp.MustCompile(`(?m)^func ((?:Test|Fuzz)[A-Za-z0-9_]+)\(`)
	pyTest := regexp.MustCompile(`(?m)^\s*def (test_[a-z0-9_]+)\(`)
	out := map[string]string{}
	for path, text := range c {
		for _, re := range []*regexp.Regexp{goTest, pyTest} {
			for _, m := range re.FindAllStringSubmatch(text, -1) {
				out[m[1]] = path
			}
		}
	}
	return out
}

// readList reads "id  # reason" lines, skipping blanks and comments.
func readList(path string) (map[string]string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		id, reason, ok := strings.Cut(line, "#")
		id, reason = strings.TrimSpace(id), strings.TrimSpace(reason)
		if !ok || reason == "" {
			return nil, fmt.Errorf("%s:%d: %q needs a reason after #", path, i+1, line)
		}
		out[id] = reason
	}
	return out, nil
}
