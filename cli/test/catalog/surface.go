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
	ID       string         `json:"id"`       // e.g. "flag run --goal"
	Kind     string         `json:"kind"`     // command, subcommand, flag, config, mcp-tool, mcp-arg, env
	Patterns []string       `json:"-"`        // regexes; one match in a test file is evidence
	All      bool           `json:"-"`        // every pattern must match the same file
	Call     *regexp.Regexp `json:"-"`        // or: matches a call that runs fernsicht (see corpus.calls)
	Scope    string         `json:"-"`        // only test files under this path (relative to cli/) count; "" = all
	Evidence []string       `json:"evidence"` // test files that use it
}

var (
	fishCmd  = regexp.MustCompile(`-n '__fish_use_subcommand' -a '([a-z-]+)'`)
	fishFlag = regexp.MustCompile(`-n '__fish_seen_subcommand_from ([a-z-]+)' -(l|s) ([a-z-]+)`)
	fishSub  = regexp.MustCompile(`-n '__fish_seen_subcommand_from ([a-z-]+)' -a '([a-z ]+)'`)
	helpFlag = regexp.MustCompile(`(?:^|[\s,\[(|])--?([a-z][a-z-]*)\b`)
	usageSub = regexp.MustCompile(`fernsicht ([a-z]+) \[?([a-z]+)\]?(?:\s|$)`)
)

func q(s string) string { return regexp.QuoteMeta(s) }

// commandItems reads commands and flags from the fish completion
// script, and subcommands from it and from each command's usage line.
// Evidence for these is a call that runs them (see corpus.calls): a
// flag counts only in a call of its own command.
func commandItems(fish string, helps map[string]string) []Item {
	var items []Item
	for _, m := range fishCmd.FindAllStringSubmatch(fish, -1) {
		c := m[1]
		re := `^` + q(c) + `( |$)`
		switch c {
		case "help":
			re = `^(help|--help|-h)( |$)`
		case "version":
			re = `^(version|--version|-V)( |$)`
		}
		items = append(items, Item{ID: "command " + c, Kind: "command", Call: regexp.MustCompile(re)})
	}
	items = append(items, Item{ID: "flag global -V", Kind: "flag", Call: regexp.MustCompile(`^-V( |$)`)})
	for _, m := range fishFlag.FindAllStringSubmatch(fish, -1) {
		c, dash, f := m[1], "--", m[3]
		if m[2] == "s" {
			dash = "-"
		}
		items = append(items, Item{ID: "flag " + c + " " + dash + f, Kind: "flag",
			Call: regexp.MustCompile(`^` + q(c) + `( .*)? ` + q(dash+f) + `(=\S*)?( |$)`)})
	}
	subs := map[string]bool{}
	for _, m := range fishSub.FindAllStringSubmatch(fish, -1) {
		for _, s := range strings.Fields(m[2]) {
			subs[m[1]+" "+s] = true
		}
	}
	for c, h := range helps {
		for _, m := range usageSub.FindAllStringSubmatch(h, -1) {
			if m[1] == c && m[2] != "flags" {
				subs[c+" "+m[2]] = true
			}
		}
	}
	for cs := range subs {
		c, s, _ := strings.Cut(cs, " ")
		items = append(items, Item{ID: "subcommand " + cs, Kind: "subcommand",
			Call: regexp.MustCompile(`^` + q(c) + ` ` + q(s) + `( |$)`)})
	}
	return items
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
				Patterns: []string{section, "(?:^|\\n|\\\\n|[\\s\"`])" + q(tag) + `\s*=\s*(?:"|'|\[|[0-9]|true\b|false\b)`}})
		}
	}
	walk(reflect.TypeOf(cfg.File{}), "", "")
	return items
}

var envName = regexp.MustCompile(`"(FERNSICHT_[A-Z_]+)[="]`)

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
		// A call of the tool: c.Tool("run", `{...}`) end to end, or a
		// {"run", `{...}`, ...} row of the unit tests' argument table.
		call := `(?:Tool\(|\{)"` + q(t.Name) + `",\s*` + "`"
		items = append(items, Item{ID: "mcp-tool " + t.Name, Kind: "mcp-tool", Patterns: []string{call}})
		var args []string
		for a := range t.InputSchema.Properties {
			args = append(args, a)
		}
		sort.Strings(args)
		for _, a := range args {
			items = append(items, Item{ID: "mcp-arg " + t.Name + "." + a, Kind: "mcp-arg",
				Patterns: []string{call + "[^`]*\"" + q(a) + `"\s*:`}})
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
type corpus map[string]*source // path relative to the repo root -> source

type source struct {
	text  string   // without comment lines
	calls []string // fernsicht invocations in it, as their literal arguments
}

var (
	// callStart finds an invocation of the binary in a test: the
	// harness runners, exec.Command(Fernsicht(t), ...), an argv slice,
	// or a unit test calling a command's function (updateCommand(...)).
	callStart = regexp.MustCompile(`\b(?:Run|RunIn|RunFrom|run|runAs)\(t,|\b(NotifyCmd)\(t,|Fernsicht\(t\),|\[\]string\{|\b([a-z]+)Command\(|\b(NewMCPClient)(?:Env)?\(`)
	group     = regexp.MustCompile(`\{([^{}]*)\}`)
	literal   = regexp.MustCompile("\"((?:[^\"\\\\]|\\\\.)*)\"|`([^`]*)`")
)

// callsOf returns each invocation in text as its string literals joined
// by spaces ("run -d --name x -- true"), up to the end of its statement.
func callsOf(text string) []string {
	var calls []string
	lines := strings.Split(text, "\n")
	for n, line := range lines {
		for _, m := range callStart.FindAllStringSubmatchIndex(line, -1) {
			rest := line[m[1]:]
			// A call written over several lines continues while a line
			// ends with a comma or an opening bracket.
			for k := n + 1; k < len(lines) && k < n+8; k++ {
				end := strings.TrimSpace(line[m[0]:m[1]] + rest)
				if !strings.HasSuffix(end, ",") && !strings.HasSuffix(end, "(") && !strings.HasSuffix(end, "{") {
					break
				}
				rest += " " + strings.TrimSpace(lines[k])
			}
			if i := strings.Index(rest, "; "); i >= 0 {
				rest = rest[:i] // an if-statement's condition is not the call
			}
			// A table of argument lists, [][]string{{"completion", "bash"}, ...}:
			// each inner list is a call.
			if m[0] >= 2 && line[m[0]-2:m[0]] == "[]" {
				for _, g := range group.FindAllStringSubmatch(rest, -1) {
					var words []string
					for _, l := range literal.FindAllStringSubmatch(g[1], -1) {
						words = append(words, l[1]+l[2])
					}
					if len(words) > 0 {
						calls = append(calls, strings.Join(words, " "))
					}
				}
				continue
			}
			var words []string
			switch {
			case m[2] >= 0: // NotifyCmd(t, env, "setup", ...)
				words = append(words, "notify")
			case m[4] >= 0: // updateCommand([]string{"--check"})
				words = append(words, line[m[4]:m[5]])
			case m[6] >= 0: // NewMCPClient(t, dir) runs `fernsicht mcp`
				words = append(words, "mcp")
			}
			for _, l := range literal.FindAllStringSubmatch(rest, -1) {
				words = append(words, l[1]+l[2])
			}
			if len(words) > 0 {
				calls = append(calls, strings.Join(words, " "))
			}
		}
	}
	return calls
}

// stripComments drops whole-line comments (Go and Python), so a flag
// named in a comment is not evidence.
func stripComments(text string) string {
	lines := strings.Split(text, "\n")
	out := lines[:0]
	for _, l := range lines {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "//") || strings.HasPrefix(t, "#") {
			continue
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}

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
			text := stripComments(string(b))
			c[filepath.ToSlash(rel)] = &source{text: text, calls: callsOf(text)}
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
	for path, src := range c {
		if it.Scope != "" && !strings.Contains(path, it.Scope) {
			continue
		}
		if it.Call != nil {
			for _, call := range src.calls {
				if it.Call.MatchString(call) {
					it.Evidence = append(it.Evidence, path)
					break
				}
			}
			continue
		}
		text := src.text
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
	for path, src := range c {
		text := src.text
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
