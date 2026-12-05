package main

import (
	"fmt"
	"os"
	"strings"
)

// completionCommand handles `fernsicht completion {bash|zsh|fish|powershell}`.
//
// Hand-rolled completion scripts (we don't depend on cobra). All four
// shells are generated from the one command/flag table below, so they
// cannot drift apart.
//
// Install (per shell):
//
//	bash:        fernsicht completion bash > /etc/bash_completion.d/fernsicht
//	             # or for one shell session: source <(fernsicht completion bash)
//	zsh:         fernsicht completion zsh > "${fpath[1]}/_fernsicht"
//	fish:        fernsicht completion fish > ~/.config/fish/completions/fernsicht.fish
//	powershell:  fernsicht completion powershell >> $PROFILE
func completionCommand(args []string) int {
	if len(args) < 1 {
		fmt.Fprintln(os.Stderr,
			"[fernsicht] error: missing shell name.")
		fmt.Fprintln(os.Stderr,
			"Usage: fernsicht completion {bash|zsh|fish|powershell}")
		return 2
	}
	if isHelpFlag(args[0]) {
		fmt.Println("Usage: fernsicht completion {bash|zsh|fish|powershell}")
		fmt.Println("Print a shell completion script to stdout.")
		return 0
	}
	shell := strings.ToLower(args[0])
	var script string
	switch shell {
	case "bash":
		script = bashCompletion()
	case "zsh":
		script = zshCompletion()
	case "fish":
		script = fishCompletion()
	case "powershell", "pwsh":
		script = powershellCompletion()
	default:
		fmt.Fprintf(os.Stderr,
			"[fernsicht] error: unsupported shell %q\n", shell)
		fmt.Fprintln(os.Stderr,
			"Supported: bash, zsh, fish, powershell")
		return 2
	}
	fmt.Print(script)
	return 0
}

// completionCmd describes one subcommand for the completion scripts.
type completionCmd struct {
	name  string
	desc  string
	flags []string // long flags, with leading dashes
}

// runCompletionFlags are the flags of `fernsicht run`.
var runCompletionFlags = []string{
	"--detach", "-d", "--json", "--name", "--state-dir", "--stall-after", "--error-pattern",
	"--no-pty", "--debug", "--no-detect", "--quiet", "--digest", "--pattern", "--config",
	"--notify", "--no-notify", "--on-end", "--no-wake", "--goal", "--expect", "--when-done",
}

// completionCmds is the one list of subcommands. Keep in sync with
// main's dispatch table and help text.
var completionCmds = []completionCmd{
	{"run", "Run a command as a recorded job (-d: detach)", runCompletionFlags},
	{"ls", "List jobs", []string{"--all", "--json", "--brief", "--mark-seen", "--cwd", "--state-dir", "--config"}},
	{"status", "Show a job's digest", []string{"--json", "--state-dir", "--config"}},
	{"wait", "Block until a job ends, stalls or matches", []string{"--until", "--timeout", "--any", "--all", "--json", "--state-dir", "--config"}},
	{"watch", "Follow a job live, one line per milestone", []string{"--every", "--json", "--state-dir", "--config"}},
	{"logs", "Show a job's output", []string{"--tail", "--errors", "--grep", "--all", "--json", "--state-dir", "--config"}},
	{"stop", "Stop a running job", []string{"--reason", "--state-dir", "--config"}},
	{"rm", "Delete jobs, stopping a running one first", []string{"--state-dir", "--config"}},
	{"card", "Show or edit a job's card", []string{"--json", "--notes", "--goal", "--expect", "--when-done", "--state-dir", "--config"}},
	{"note", "Leave a note on a job's card", []string{"--state-dir", "--config"}},
	{"follow", "Get one message when a job ends or reaches a point", []string{"--until", "--codex", "--notify", "--command", "--timeout", "--json", "--state-dir", "--config"}},
	{"unfollow", "Stop following a job", []string{"--state-dir", "--config"}},
	{"agents", "Teach coding agents to use fernsicht (AGENTS.md)", []string{"--file"}},
	{"mcp", "Serve the job commands over MCP (stdio)", nil},
	{"notify", "Set up and test alerts (setup, test)", []string{"--server", "--desktop", "--force", "--config"}},
	{"demo", "Try a one-minute demo job", nil},
	{"doctor", "Check that fernsicht works here", []string{"--state-dir", "--config"}},
	{"completion", "Generate shell completion scripts", nil},
	{"update", "Check for a newer version and show how to upgrade", []string{"--check"}},
	{"version", "Print version + build info", nil},
	{"help", "Show help", nil},
}

var completionShells = []string{"bash", "zsh", "fish", "powershell"}

func completionNames() []string {
	var n []string
	for _, c := range completionCmds {
		n = append(n, c.name)
	}
	return n
}

func bashCompletion() string {
	var b strings.Builder
	b.WriteString(`# fernsicht completion for bash. Install:
#   source <(fernsicht completion bash)         # this shell only
#   fernsicht completion bash > /etc/bash_completion.d/fernsicht  # system-wide
# Re-run after upgrading fernsicht to pick up new subcommands / flags.

_fernsicht() {
    local cur cmd
    COMPREPLY=()
    cur="${COMP_WORDS[COMP_CWORD]}"

    if [ "$COMP_CWORD" -eq 1 ]; then
        COMPREPLY=( $(compgen -W "` + strings.Join(completionNames(), " ") + ` --help --version" -- "$cur") )
        return 0
    fi

    cmd="${COMP_WORDS[1]}"
    case "$cmd" in
        run)
            # After "run --", anything goes; before "--", suggest flags.
            for w in "${COMP_WORDS[@]}"; do
                if [ "$w" = "--" ]; then return 0; fi
            done
            COMPREPLY=( $(compgen -W "` + strings.Join(runCompletionFlags, " ") + ` --" -- "$cur") )
            ;;
        completion)
            COMPREPLY=( $(compgen -W "` + strings.Join(completionShells, " ") + `" -- "$cur") )
            ;;
`)
	for _, c := range completionCmds {
		if c.name == "run" || c.name == "completion" || len(c.flags) == 0 {
			continue
		}
		fmt.Fprintf(&b, "        %s)\n            COMPREPLY=( $(compgen -W \"%s\" -- \"$cur\") )\n            ;;\n",
			c.name, strings.Join(c.flags, " "))
	}
	b.WriteString("    esac\n}\ncomplete -F _fernsicht fernsicht\n")
	return b.String()
}

func zshCompletion() string {
	var b strings.Builder
	b.WriteString(`#compdef fernsicht
# fernsicht completion for zsh. Install:
#   fernsicht completion zsh > "${fpath[1]}/_fernsicht"
# Then re-run compinit.

_fernsicht() {
    local -a subcommands
    subcommands=(
`)
	for _, c := range completionCmds {
		fmt.Fprintf(&b, "        '%s:%s'\n", c.name, c.desc)
	}
	b.WriteString(`    )
    if (( CURRENT == 2 )); then
        _describe 'subcommand' subcommands
        return
    fi

    case $words[2] in
        completion)
            _values 'shell' ` + strings.Join(completionShells, " ") + `
            ;;
`)
	for _, c := range completionCmds {
		if c.name == "completion" || len(c.flags) == 0 {
			continue
		}
		fmt.Fprintf(&b, "        %s)\n            _values '%s flag' %s\n            ;;\n",
			c.name, c.name, strings.Join(c.flags, " "))
	}
	b.WriteString("    esac\n}\n_fernsicht \"$@\"\n")
	return b.String()
}

func fishCompletion() string {
	var b strings.Builder
	b.WriteString(`# fernsicht completion for fish. Install:
#   fernsicht completion fish > ~/.config/fish/completions/fernsicht.fish

`)
	for _, c := range completionCmds {
		fmt.Fprintf(&b, "complete -c fernsicht -f -n '__fish_use_subcommand' -a '%s' -d '%s'\n", c.name, c.desc)
	}
	fmt.Fprintf(&b, "\ncomplete -c fernsicht -f -n '__fish_seen_subcommand_from completion' -a '%s'\n",
		strings.Join(completionShells, " "))
	for _, c := range completionCmds {
		for _, f := range c.flags {
			opt := "-l " + strings.TrimPrefix(f, "--")
			if !strings.HasPrefix(f, "--") {
				opt = "-s " + strings.TrimPrefix(f, "-")
			}
			fmt.Fprintf(&b, "complete -c fernsicht -f -n '__fish_seen_subcommand_from %s' %s\n", c.name, opt)
		}
	}
	return b.String()
}

func powershellCompletion() string {
	var b strings.Builder
	b.WriteString(`# fernsicht completion for PowerShell. Install:
#   fernsicht completion powershell >> $PROFILE
# Reload your profile (or open a new shell) afterwards.

Register-ArgumentCompleter -Native -CommandName fernsicht -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)

    $commands = @(
`)
	for _, c := range completionCmds {
		fmt.Fprintf(&b, "        @{name='%s'; desc='%s'}\n", c.name, c.desc)
	}
	b.WriteString(`    )

    $tokens = $commandAst.CommandElements
    if ($tokens.Count -le 1 -or ($tokens.Count -eq 2 -and $wordToComplete -ne '')) {
        $commands | Where-Object { $_.name -like "$wordToComplete*" } | ForEach-Object {
            [System.Management.Automation.CompletionResult]::new($_.name, $_.name,
                'ParameterValue', $_.desc)
        }
        return
    }

    $options = switch ($tokens[1].Value) {
        'completion' { @(` + psList(completionShells) + `) }
`)
	for _, c := range completionCmds {
		if c.name == "completion" || len(c.flags) == 0 {
			continue
		}
		fmt.Fprintf(&b, "        '%s' { @(%s) }\n", c.name, psList(c.flags))
	}
	b.WriteString(`        default { @() }
    }
    $options | Where-Object { $_ -like "$wordToComplete*" } | ForEach-Object {
        [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterName', $_)
    }
}
`)
	return b.String()
}

func psList(items []string) string {
	q := make([]string, len(items))
	for i, it := range items {
		q[i] = "'" + it + "'"
	}
	return strings.Join(q, ",")
}
