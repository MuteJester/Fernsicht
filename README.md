<p align="center">
  <img src="./.github/assets/fernsight_icon_circle.png" alt="Fernsicht logo" width="140" />
</p>

<h1 align="center">Fernsicht</h1>

<p align="center">
  Your agent starts a 6-hour run. You, and the next agent session, find out whether it finished, failed or got stuck. A local job supervisor for long-running commands: no server, no signup, no code changes.
</p>

<p align="center">
  <a href="https://fernsicht.space">Website</a>
  ·
  <a href="https://github.com/MuteJester/Fernsicht/issues">Report an Issue</a>
</p>

<p align="center">
  <a href="https://github.com/MuteJester/Fernsicht/actions/workflows/ci.yml"><img src="https://github.com/MuteJester/Fernsicht/actions/workflows/ci.yml/badge.svg" alt="CI status" /></a>
  <a href="https://pypi.org/project/fernsicht/"><img src="https://img.shields.io/pypi/v/fernsicht?color=3776ab&label=pypi" alt="PyPI version" /></a>
  <a href="https://pypi.org/project/fernsicht/"><img src="https://img.shields.io/pypi/dm/fernsicht?color=3776ab&label=pypi%20downloads" alt="PyPI downloads" /></a>
  <a href="https://github.com/MuteJester/Fernsicht/releases/latest"><img src="https://img.shields.io/github/v/release/MuteJester/Fernsicht?include_prereleases&label=release" alt="Latest release" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-blue" alt="License: Apache-2.0" /></a>
</p>

---

## Why Fernsicht

Your coding agent starts a training run, a bioinformatics pipeline, a simulation or a two-hour test suite. Then the session ends, gets compacted or cleared, or you switch to another agent. Agents' own background commands live and die with their session, so nobody is left watching the job: did it finish, fail, or hang at 40% three hours ago?

Fernsicht runs the command as a local job and records its progress (%, ETA, rate), its error lines and how it ended.

- **Outlives the session.** `fernsicht run -d` starts the job and returns. It keeps running when the agent's session ends, and the next session (any agent's, or yours) sees how it went with `fernsicht ls`.
- **One list for every agent and for you.** Claude Code, Codex, Cursor, an MCP client and your terminal all see the same jobs.
- **Stuck or just slow.** A job is stalled when its progress bar stops advancing, or, with no bar running, when its output goes quiet **and** its CPU goes idle, so a silent evaluation phase after training is not a false alarm. A job that keeps a CPU busy but prints nothing for an hour gets one `BUSY, SILENT` warning, since a hang can spin a core too. `fernsicht wait` exits with a code an agent can branch on (0 succeeded, 1 failed, 3 stalled, ...).
- **Short answers.** A few lines with the progress and the error lines, never 10,000 lines of progress bar in the agent's context.
- **Tells you.** A phone push (ntfy), a desktop notification, a webhook or your own command when a job fails, stalls or finishes, including the jobs your agent starts while you are away.
- **Wakes Codex (experimental).** A job started from a Codex session queues a message to that session when it ends or stalls, so the agent need not poll.
- **No code changes, nothing leaves your machine.** It auto-detects tqdm bars and `[n/N]`, `N/M`, `N of M`, `Epoch n/N` and percent progress lines. Job state is plain files; nothing is sent except the alerts you set up.

### What waiting costs an agent

A [scripted-agent benchmark](bench/README.md) ran real 4-minute jobs and the real commands an agent issues, and counted what the agent reads. The agent's decisions are scripted and no model is called, so token figures are estimates (bytes / 4). Medians of 3 runs; the full tables are in [`bench/results/summary.md`](bench/results/summary.md).

| job | agent's own background command + notice | `fernsicht run --digest` in the background | polling `tail` every 30 s |
|---|---|---|---|
| training that succeeds | 3 turns · 1,237 tokens read | 3 turns · 178 tokens read | 10 turns · 5,627 tokens read |
| training that runs out of memory | 3 turns · 795 tokens read | 3 turns · 356 tokens read | 7 turns · 2,255 tokens read |
| noisy pipeline that fails | 3 turns · 7,632 tokens read | 3 turns · 315 tokens read | 8 turns · 4,928 tokens read |

What it shows: fernsicht costs the same number of turns as an agent tool's own background command, its answer is 2 to 24 times smaller and holds the error lines, and polling costs more turns the longer the job runs (241 turns for a 2-hour job at 30 s). What it does not show: the agent's own background command dies with the session, while a fernsicht job and its record outlive it. Where the agent's tool has no background notice, `fernsicht wait` in a loop costs about what a bounded `tail --pid` wait does.

## Quick Start

<details open>
<summary><b>CLI — wraps any command, in any language</b></summary>

### 1. Install

**1.0 is not released yet.** Until it ships, build from source (Go 1.26+):

```bash
go install github.com/MuteJester/fernsicht/cli/cmd/fernsicht@main
```

`go install` puts the binary in `$(go env GOPATH)/bin` (usually `~/go/bin`); if `fernsicht --version` says "command not found", add that folder to your `PATH`, e.g. `export PATH="$PATH:$(go env GOPATH)/bin"` in your shell profile.

Once 1.0 is out, any one of these (each installs the same single binary; Linux, macOS and Windows on x86-64 and ARM64):

**pip, uv or pipx** (the package carries the binary; nothing else is needed)
```bash
pip install fernsicht          # or: uv tool install fernsicht, pipx install fernsicht
uvx fernsicht demo             # try it without installing
```

**Homebrew** (macOS, Linux)
```bash
brew install MuteJester/fernsicht/fernsicht
```

**Scoop** (Windows)
```powershell
scoop bucket add fernsicht https://github.com/MuteJester/scoop-fernsicht
scoop install fernsicht
```

**Install script** (checks the release's SHA-256 before installing)
```bash
curl -fsSL https://github.com/MuteJester/Fernsicht/releases/download/cli/v1.0.0/install.sh | VERSION=cli/v1.0.0 sh
```
```powershell
$env:VERSION = "cli/v1.0.0"; irm https://github.com/MuteJester/Fernsicht/releases/download/cli/v1.0.0/install.ps1 | iex
```

Verify:
```bash
fernsicht --version
```

### 2. Try the demo

Run `fernsicht demo`. It starts a one-minute demo job in the background and watches it fill in. Nothing to set up, nothing leaves your machine.

### 3. Run a long command as a job
```bash
fernsicht run -d --name train -- python train.py   # start it in the background
fernsicht ls                                       # every job: state, %, ETA, age
fernsicht wait train                               # block until it ends; the exit code says how
```

`wait` exits 0 when the job succeeded, 1 when it failed, 2 when it was canceled or lost, 3 when it stalled and 4 when it timed out still running. `fernsicht status train` prints a short digest, and `fernsicht watch train` prints one line per milestone.

Auto-detects tqdm bars and `[n/N]`, `N/M`, `N of M` (e.g. snakemake), `Epoch n/N` and percent progress lines. For explicit progress from any program, emit lines prefixed with `__fernsicht__`.

See [`cli/README.md`](cli/README.md) and [`cli/docs/`](cli/docs/) for flags, recipes, and troubleshooting.
</details>

<details>
<summary><b>Python SDK</b></summary>

### 1. Install
```bash
pip install fernsicht
```

This also installs the `fernsicht` command (from 1.0 on).

### 2. Wrap your loop
```python
import time
from fernsicht import blick  # "blick": German for glance — a companion to "Fernsicht" (far view)

for _ in blick(range(100), desc="Training"):
    time.sleep(0.1)
```

### 3. Run it as a job
```bash
fernsicht run -d --name train -- python train.py
fernsicht status train   # running · 42% (42/100 it) · ETA ...
```
</details>

The Python SDK is optional: it reports exact progress to `fernsicht` when your script runs under it (`fernsicht run` sets `FERNSICHT_JOB`), and is a plain progress bar otherwise. Any language can do the same by printing `__fernsicht__` lines; see [`cli/docs/magic-prefix.md`](cli/docs/magic-prefix.md).

## Alerts

Get told when a job fails, stalls or finishes, on your phone or desktop:

```bash
fernsicht notify setup          # creates a private ntfy topic and shows its QR code
fernsicht notify test           # sends one test alert
```

Scan the QR code with the [ntfy](https://ntfy.sh) app (Android, iOS) and you are done. `--server URL` uses a self-hosted ntfy; `--desktop` adds desktop notifications. `[notify]` in `~/.config/fernsicht/config.toml` can also set a `webhook` or a `command`.

- By default you hear about failures, stalls and successes (`on = [...]`), but only for jobs that ran at least a minute (`min_duration`). At most three stall alerts per job.
- `fernsicht run --notify` alerts for this job however short it is; `--no-notify` keeps it quiet. `--on-end 'cmd'` runs your command when this one job ends.
- A phone, desktop or command alert holds the job's name, outcome, duration, progress and host, never its output or command line. A webhook gets the job record, which includes the command line and working directory, but never the output.

## Job cards

A running job carries its own context. Whoever finds it, a person or an agent that never met the one who started it, reads one short card instead of digging through scripts:

```
fernsicht run -d --name train --goal "retrain on replicate set 3" --expect "val loss under 0.21" \
    --when-done "compare with exp2 and update the figure" -- python train.py
fernsicht card train        # who started it and when, git commit, progress, CPU and RAM, goal, notes
fernsicht note train "exp2 baseline is runs/exp2/best.pt"
fernsicht follow train      # blocks, then one line: the outcome and the when-done step
```

Every line on a card has a limit (200 characters by default, `[cards]` in the config), so reading one stays cheap. Notes are signed (`claude-code 01ca7fcd`, `codex 7b1e22aa`, `terminal`) and shown as information, not instructions. `follow --codex`, `--notify` or `--command` registers a follower that the job's supervisor tells once, when the job ends or reaches a point (`--until progress:0.5`). Card text stays on your machine: ntfy and webhook alerts never carry it. See [`card`](cli/docs/cli.md#fernsicht-card) and [`follow`](cli/docs/cli.md#fernsicht-follow).

## Use with coding agents

Agents use Fernsicht through its CLI. A job started in one session can be checked from any later session, by any agent.

**Claude Code.** Install the plugin:

```
/plugin marketplace add MuteJester/Fernsicht
/plugin install fernsicht@fernsicht
```

It adds two things:
- **A skill**, so Claude runs long commands as background `fernsicht run --digest` commands (one short digest when they end instead of the whole log), or with `fernsicht run -d` plus a background `fernsicht wait` when a job must outlive the session, instead of `sleep` loops.
- **A session-start report** of jobs that are running or that finished unseen. See [`plugins/fernsicht`](plugins/fernsicht/README.md).

**Codex, Cursor, Copilot and other agents that read `AGENTS.md`:**

```bash
fernsicht agents install                   # adds a short instructions block to ./AGENTS.md
```

In Codex (experimental), a job started with `fernsicht run -d` also queues a message to the session that started it when it ends, on its first stall and on a busy-silent warning, through `codex queue`. `--no-wake` turns that off for a job; see [Codex wake](cli/docs/cli.md#codex-wake).

**Gemini CLI:** `fernsicht agents install --file GEMINI.md`.

**MCP clients without a shell** (Claude Desktop, chat apps, IDE agents that prefer MCP): `fernsicht mcp` serves the same job commands as nine MCP tools (`run`, `list`, `status`, `wait`, `logs`, `stop`, `rm`, `card`, `note`). Add it to the client's config, for example `claude_desktop_config.json` or Cursor's `.cursor/mcp.json`:

```json
{"mcpServers": {"fernsicht": {"command": "fernsicht", "args": ["mcp"]}}}
```

Desktop apps often start with a short `PATH`; if the client cannot find `fernsicht`, put the full path from `which fernsicht` (Windows: `where fernsicht`) in `"command"`. Claude Code can add it with `claude mcp add fernsicht -- fernsicht mcp`, but rarely needs to: it has a shell, and the plugin's skill and the CLI cost fewer tokens than nine tool schemas. Jobs started through MCP are ordinary jobs, so `fernsicht ls` shows them and they keep running when the client quits.

**Anything else:** paste the output of `fernsicht agents snippet` into the agent's instructions.

## Repository Layout

```text
cli/             Go CLI — local job supervisor: `fernsicht run -d -- <command>`, `wait`, `ls`
publishers/
  python/        Python SDK (pip install fernsicht)
plugins/         Claude Code plugin (skill + session-start report)
.claude-plugin/  Plugin marketplace manifest
site/            Static website → fernsicht.space
docs/            Job format spec
```

## Community & Support

- Bugs, feature requests, recipes — [github.com/MuteJester/Fernsicht/issues](https://github.com/MuteJester/Fernsicht/issues)
- Security disclosures — see [`SECURITY.md`](SECURITY.md)

## License

[Apache-2.0](./LICENSE). Use it, embed it and ship it in open or closed source; keep the license and notices. Releases up to 0.1.x were published under AGPL-3.0.
