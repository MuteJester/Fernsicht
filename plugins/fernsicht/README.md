# Fernsicht plugin for Claude Code

Teaches Claude Code to run long commands as [fernsicht](https://github.com/MuteJester/Fernsicht) jobs and to wait on them without polling, and tells each new session which jobs finished while nobody was looking.

## Install

The plugin calls the `fernsicht` binary, so install that first, with
`pip install fernsicht`, Homebrew, Scoop or the install script (see
[Install](https://github.com/MuteJester/Fernsicht#1-install)). Before
1.0 is released, build it from source:

```bash
go install github.com/MuteJester/fernsicht/cli/cmd/fernsicht@main
```

Then, in Claude Code:

```
/plugin marketplace add MuteJester/Fernsicht
/plugin install fernsicht@fernsicht
```

The plugin uses the CLI only and ships no MCP server: Claude Code has a shell, and nine MCP tool schemas would cost tokens in every session for answers the CLI already gives. To use `fernsicht mcp` anyway: `claude mcp add fernsicht -- fernsicht mcp`.

## What it adds

- **The `long-jobs` skill**, which covers:
  - running a long command as a background `fernsicht run --digest`, which returns one short digest when it ends instead of the whole log;
  - `fernsicht run -d` plus a background `fernsicht wait` when a job must outlive the session, never `sleep` loops;
  - `fernsicht watch` in the Monitor tool only when progress is wanted, since each line costs a turn;
  - reading `status` and `logs --errors` instead of whole logs;
  - what each outcome means.
- **A session-start report.** When a session starts, resumes, clears or compacts, it runs `fernsicht ls --brief --mark-seen --cwd "$CLAUDE_PROJECT_DIR"`. That covers jobs started in this project only; jobs from other projects are counted on one line and left for their own sessions. If any job is running, or finished without being reported, the session opens with lines such as:

  ```
  fernsicht jobs (running, or finished and not yet reported; `fernsicht status <id>` for details):
  job 9 "train" running 12m · 82%
  job 7 "align" FAILED 40m ago · 95% (unseen)
  ```

  A finished job is reported once. When there is nothing to report, or `fernsicht` is not installed, the hook prints nothing.

## Turning it off

Run `/plugin disable fernsicht@fernsicht`, or `/plugin uninstall fernsicht@fernsicht`.
