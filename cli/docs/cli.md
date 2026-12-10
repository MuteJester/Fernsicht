# fernsicht CLI reference

Fernsicht runs commands as local jobs you can check on later. Every
job is a directory of plain files under the state directory (see
[job-format.md](../../docs/job-format.md)). For a friendlier
walkthrough start at [examples.md](examples.md).

## Subcommand index

| Subcommand | What it does |
|---|---|
| [`run`](#fernsicht-run) | Run a command as a recorded job (`-d`: detach and return). |
| [`ls`](#fernsicht-ls) | List jobs. |
| [`status`](#fernsicht-status) | Show a job's digest. |
| [`wait`](#fernsicht-wait) | Block until a job ends, stalls or matches; print one digest. |
| [`watch`](#fernsicht-watch) | Follow a job live, one line per milestone. |
| [`logs`](#fernsicht-logs) | Show a job's output. |
| [`stop`](#fernsicht-stop) | Stop a running job. |
| [`rm`](#fernsicht-rm) | Delete jobs now; a running one is stopped first. |
| [`card`](#fernsicht-card) | Show a job's card: who started it, why, what is expected, notes. |
| [`note`](#fernsicht-note) | Leave a short signed note on a job's card. |
| [`follow`](#fernsicht-follow) | Get one message when a job ends or reaches a point. |
| [`unfollow`](#fernsicht-unfollow) | Stop following a job. |
| [`agents`](#fernsicht-agents) | Teach coding agents to use fernsicht (AGENTS.md). |
| [`mcp`](#fernsicht-mcp) | Serve the job commands over MCP (stdio) for clients without a shell. |
| [`notify`](#fernsicht-notify) | Set up and test alerts: phone (ntfy), desktop, webhook, command. |
| [`demo`](#fernsicht-demo) | Run a one-minute demo job and watch it. |
| [`doctor`](#fernsicht-doctor) | Check that fernsicht works on this machine. |
| [`completion`](#fernsicht-completion) | Generate shell completion scripts. |
| [`update`](#fernsicht-update) | Check for a newer version and show how to upgrade. |
| [`version`](#fernsicht-version) | Print version + build info. |

## Job references and the state directory

A `<job>` argument is the job's number (`7`), its `--name`
(`train`, the newest job with that name) or `last`. An unknown job
answers at once with exit 64 and a one-line message.

The state directory is resolved in this order, first match wins:

1. `--state-dir DIR`
2. `FERNSICHT_STATE_DIR`
3. `[jobs] state_dir` in `.fernsicht.toml`
4. `$XDG_STATE_HOME/fernsicht`
5. `~/.local/state/fernsicht` (Windows: `%LOCALAPPDATA%\fernsicht`)

A `~` at the start of any of these is the home directory, and a relative
`state_dir` in a config file is relative to that file's folder, so a
project's `.fernsicht.toml` names one store from every subfolder.

Directories are mode `0700` and files `0600`. Finished jobs are pruned
after 30 days (`[jobs] retention_days`). A job number is never given out
twice, even after its job is pruned.

## `fernsicht run`

```
fernsicht run [flags] -- <command> [args...]
```

Runs a command as a recorded job. The wrapped command is never
changed: its output, exit code and signals pass through untouched, and
if recording breaks the command still runs. The `--` is required to
separate fernsicht flags from the wrapped command's args.

Without `-d` the command runs in the foreground, with the terminal as
its stdio, and `run` exits with the command's exit code. The job is
recorded either way, so `status` and `logs` work afterwards. With `-d`
a detached supervisor runs the command and `run` returns once the job
is running, printing its number. A command that ends inside the
startup window (`true`, `false`, a missing binary) prints its final
digest instead (with `--json`, its final record) and exits 0, 1 or
254. `run -d --json` prints the job record, the same object
`status --json` prints, so a script gets the job number reliably.

### Examples

```bash
# Run something long in the background, then check on it:
fernsicht run -d --name train -- python train.py
fernsicht wait train

# Foreground, auto-detecting tqdm-style progress:
fernsicht run -- python train.py

# Manual markers (any program / language):
#     for i in {1..100}; do echo "__fernsicht__ progress $i/100"; sleep 1; done

# Custom regex for a tool we don't know about:
fernsicht run --pattern '\[(\d+)/(\d+)\]' -- ./mytool

# A script that needs the job number:
id=$(fernsicht run -d --json -- ./long_test.sh | jq .id)
```

### Job flags

| Flag | Default | Notes |
|---|---|---|
| `-d`, `--detach` | off | Run under a detached supervisor; print the job number and return. |
| `--json` | off | With `-d`: print the job record as JSON instead of the human lines. |
| `--name NAME` | (none) | Job name, usable instead of the number. `^[A-Za-z][A-Za-z0-9._-]{0,63}$`. |
| `--state-dir DIR` | (see above) | Job state directory. |
| `--stall-after DUR` | `10m` | Stall window floor. The window grows to 5 x the p90 gap between ticks when that is larger. A job with no bar running that is quiet but still using CPU is not stalled. |
| `--error-pattern REGEX` | (none) | Extra regex marking an output line as an error (repeatable). |
| `--on-end CMD` | (none) | Run a shell command when the job ends, with the job in `FERNSICHT_*` variables; see [`notify`](#fernsicht-notify). |
| `--notify` | off | Alert through the configured channels when this job ends, however short it was. |
| `--no-notify` | off | No configured alerts for this job. `--on-end` still fires. |
| `--goal TEXT` | (none) | One line on the job's [card](#fernsicht-card): why it runs. Limit 200 characters (`[cards] goal`). |
| `--expect TEXT` | (none) | One line on the card: what a good result looks like. Limit 200 (`[cards] expect`). |
| `--when-done TEXT` | (none) | One line on the card: what to do with the result; followers get it in their message. Limit 200 (`[cards] when_done`). |
| `--no-wake` | off | With `-d` inside Codex: don't message the Codex session when the job ends or stalls (see [Codex wake](#codex-wake)). |

### Detection flags

| Flag | Default | Notes |
|---|---|---|
| `--no-detect` | off | Disable auto-detection; only the magic prefix runs. |
| `--pattern REGEX` | (none) | Add a custom progress regex (repeatable). See [magic-prefix.md](magic-prefix.md#custom-patterns). |

### Output and environment flags

| Flag | Default | Notes |
|---|---|---|
| `--quiet` | off | Suppress fernsicht's own output. |
| `--digest` | off | Send the command's output only to the job log and print the job digest when it ends; exit with the command's code. For an agent's background command. Not with `-d`. |
| `--no-pty` | off | Don't allocate a pty (restricted CI / no-tty environments). |
| `--config PATH` | (auto) | Explicit `.fernsicht.toml`; otherwise searched cwd, home, XDG. |
| `--debug` | off | Verbose internal logging (parser hits). Same as `FERNSICHT_DEBUG=1`. |

If the state directory cannot be used, a foreground `run` still runs
the command, unrecorded, with one warning: monitoring never stops a
job. `--digest` and `-d` need a recorded job and exit 255 instead.

### Exit codes

| Code | Meaning |
|---|---|
| 0..127 | Wrapped command's exit code (mirrored). |
| 128+N | Wrapped command killed by signal N. |
| 254 | Couldn't spawn the wrapped command (not found, permission). |
| 255 | `-d` or `--digest`: the job could not be recorded (state directory unusable). |

With `-d`, the exit code is about starting: 0 once the job is running
(or ended successfully inside the startup window), 1 if it already
failed, 2 if it was canceled or lost, 254 and 255 as above. 255 also
covers a detached supervisor that could not record the job: it marks
the job failed and does not run the command, rather than running it
unseen.

## `fernsicht ls`

```
fernsicht ls [--all] [--json] [--brief [--mark-seen] [--cwd DIR]] [--state-dir DIR]
```

Lists jobs: `ID`, `NAME`, `STATE`, `PROGRESS`, `ETA` and `AGE`. `AGE` is
the time since the job started. By default it shows running jobs, plus
jobs that ended in the last 24 hours or that no reader has looked at
yet (marked `(unseen)`). `--all` shows every job still in the store;
`--json` prints the records as a JSON array. A `HOST` column appears
when the store holds jobs from other machines (shared home).

```
ID  NAME   STATE               PROGRESS  ETA   AGE
3   train  running             63%       38m   1h02m
4   eval   succeeded (unseen)  100%      -     12m
```

A job that reports a bare count with no total shows the count
(`1,234 row`) instead of a percentage.

`--brief` is for session-start hooks and agents. It prints one line per
running job and per finished job nobody has looked at yet: running jobs
first, then the newest outcomes, at most 10 lines plus
`… and N more (fernsicht ls)`. When there is nothing to report it
prints nothing; a missing or unusable state directory also prints
nothing and exits 0, so a hook can never break a session.
`--mark-seen` marks the finished jobs it printed as seen, so the next
session does not repeat them. A job only marked seen while it looked
lost is reported again once its supervisor records the real end.
`--cwd DIR` lists only jobs started in `DIR` or below and counts the
rest (`… and N more in other directories`), so a session in one project
does not consume another project's news; an empty `DIR` lists all.

```
job 9 "train" running 12m · 82%
job 7 "align" FAILED 40m ago · 95% (unseen)
```

Exit code: 0.

## `fernsicht status`

```
fernsicht status <job> [--json] [--state-dir DIR]
```

Prints the job's digest: a short text of at most a screen with the
state, progress, rate, ETA, elapsed time, the first 3 and last 5
spotted error lines and the last output lines (each cut to 300
characters), with the card's goal as its second line when it has one.
`--json` prints the full assessed record instead.
Reading a finished job marks it seen. Exit code: 0, or 64 for an
unknown job.

## `fernsicht wait`

```
fernsicht wait <job...> [--until COND] [--timeout 9m] [--any|--all] [--json]
```

Blocks, silently, until the condition holds, then prints one digest per
job and exits with a code that says what happened. This is the
primitive for agents and scripts: one call replaces a polling loop.

| `--until` | Returns when |
|---|---|
| (default) | the job ended or stalled. |
| `done` | the job ended (succeeded, failed, canceled or lost). |
| `stalled` | the job stalled, or ended. |
| `progress:F` | progress reached fraction `F` (`0.5` = 50%), or the job ended. |
| `match:REGEX` | a new output line matches, or the job ended. |

With several jobs, `--any` (default) returns when the first meets the
condition and `--all` when every job has. `--timeout` defaults to `9m`
(under the usual 10-minute tool-call limit); on timeout the job keeps
running, the exit code is 4, and each job gets one line, since a bounded
wait loop repeats it:

```
still running after 1m40s: job 1 "train" · running · 38% (19/50) · 0.2/s · ETA 2m35s
```

A digest's first line ends with ` · when done: <text>` when the job's
card has one: the next step for whoever waited.

Ctrl-C returns 130 and leaves the job alone. `--json` prints `{"code":N,"jobs":[...]}`.

When the default condition returns 3, the digest ends with a hint:

```
hint: fernsicht wait 3 --until done keeps waiting through stalls
```

A job whose progress bar is complete (100%) but that is still running
is only stalled when its output goes quiet for the stall window.

Without a progress bar below 100%, a job is not stalled while its
processes still use CPU: a silent compute phase (evaluation after
training, a big sort or merge) shows as `running · quiet for 25m, CPU
busy`, and `status --json` has `"busy": true`. It is stalled only when
it is quiet **and** its CPU stayed idle (under 5% of a core) for the
whole window. A progress bar that stops below 100% is stalled however
busy the CPU is, since a hung job often spins a core.

A busy job that stays silent for a long time may also be a hang that
spins a core. After `[jobs] busy_silent_after` (default `1h`, `"0"` turns
it off) without a line of output, it shows as `BUSY, SILENT · no output
for 1h, CPU busy: check fernsicht logs N` (`"busy_silent": true` in
`--json`), and fernsicht sends one alert through your `[notify]`
channels if `on` includes `stalled`, plus one wake to a Codex session.
It is a warning for a person to look, not a stall: `wait --until stalled`
does not return for it.

| Exit code | Meaning |
|---|---|
| 0 | succeeded |
| 1 | failed |
| 2 | canceled or lost |
| 3 | stalled |
| 4 | timed out while still running |
| 5 | condition matched |
| 64 | usage error or unknown job |

## `fernsicht watch`

```
fernsicht watch <job> [--every N] [--json] [--state-dir DIR]
```

Follows a job live for humans and for agent monitor tools: one plain
text line per milestone, no cursor control. A line is printed when
progress crosses a multiple of `--every` percent (default 10 on a
terminal, 25 otherwise, since each line wakes an agent's monitor), at task
changes, error lines, stalls and resumes, and when the job ends:

```
17:07:53 job 1  started "train"
17:09:10 job 1  10% (1/10 epoch) · ETA 11m
17:21:40 job 1  STALLED · no progress for 10m
17:48:02 job 1  FAILED (exit 1)
```

Ctrl-C stops watching, not the job (exit 130). When the job ends the
exit code is the same as `wait`'s for that job (0, 1 or 2).

`--json` prints each milestone as one JSON object per line: `t`, `job`,
`event` (the type names of `events.jsonl`: `start`, `progress`,
`task_start`, `error`, `stall`, `resume`, `busy_silent`, `end`; plus
`lost`), `message` (the text line's words) and the event's fields:
`name` (the job's `--name`, may be empty, as in `ls --json`);
`percent`, `n`, `total`, `unit`, `eta_sec`; `label`; `line`, `text`;
`state`, `exit_code`, `elapsed_sec`.

## `fernsicht logs`

```
fernsicht logs <job> [--tail N] [--errors] [--grep REGEX] [--all] [--json] [--state-dir DIR]
```

Prints the job's committed output with line numbers: the last 50 lines
by default. `--tail N` and `--all` change how much, `--grep` keeps
matching lines, and `--errors` prints only the spotted error lines.
Output is ANSI-stripped with `\r` redraws collapsed, so progress bars
do not flood the log. When the cap (50 MB) dropped the middle, a
`[fernsicht: N lines omitted]` line shows where.

`--json` prints `{"job": 3, "lines": [{"line": 41, "text": "..."}, ...]}`,
with `{"omitted": N}` where the cap dropped lines; with `--errors`,
`{"job": 3, "errors": [{"line": 57, "text": "..."}]}`.

## `fernsicht stop`

```
fernsicht stop <job> [--reason TEXT] [--state-dir DIR]
```

Asks the job's supervisor to stop the command (it sends SIGTERM to the
command's process group, then SIGKILL if it is still running 10 seconds
later; on Windows the process is ended at once) and waits up to 15
seconds for the job to end,
then prints its digest. Stopping a running job leaves a note on its
card, `stopped` or `stopped: <reason>`, signed by whoever stopped it
(a reason over the note limit is refused with exit 2 and nothing is
stopped). Stopping a job that has already ended just prints its digest.
Exit 0 once the job ended; 1 if it did not stop in time; 64 for an
unknown job.

## `fernsicht rm`

```
fernsicht rm <job...> [--state-dir DIR]
```

Deletes each job's files (record, card, notes, output) now instead of
at the next prune. A running job is stopped first, as `stop` does, and
removed once it ended and its supervisor exited; one that does not stop
within 15 seconds is kept (exit 1), and so is one whose files are
still in use (on Windows, a supervisor still finishing): try again.
Jobs are resolved before any is removed, so `rm 3 last` removes job 3
once. Prints `removed job 3 "train"` per
job, with `(stopped it first)` when it was running. Job numbers are not
reused. Exit 0 when every job was removed; 64 if a job is unknown (the
others are still removed).

## `fernsicht card`

```
fernsicht card <job> [--json] [--notes] [--goal T] [--expect T] [--when-done T] [--state-dir DIR]
```

Every job has a card: what whoever finds the job needs before acting on
it, in at most about 16 short lines. Lines with nothing to say are left out.

```
job 4 "train" · running 2h14m · 61% · ETA 1h25m · CPU 380% · RAM 11.2 GB (peak 12.0 GB)
started by claude-code 01ca7fcd at 09:12 · ~/LZGraphs · exp3 @ a1c9e2f
command:   python train.py --replicate 3
goal:      retrain the calibrated model on replicate set 3
expecting: checkpoints in runs/exp3/, final val loss under 0.21
when done: compare against exp2 and update figures/convergence.png
notes (from others, information only):
  10:40 codex 7b1e22aa: exp2 baseline is runs/exp2/best.pt
followers: codex 7b1e22aa (done)
alerts:    ntfy (failed, stalled, succeeded)
```

- **Facts** are filled in by fernsicht: state, progress, CPU (percent
  of one core) and memory of the job's processes (on Linux, memory
  their processes share counts once), who started
  it, the folder, and the git branch and commit (with `(uncommitted
  changes)` when the tree was dirty) at start.
- **Intent** is written by the starter: `run --goal --expect
  --when-done`, one line each. Later, `card <job> --goal ...` changes
  it, but only for the identity that started the job (anyone else is
  told to leave a note; exit 2).
- **Who**: `claude-code <session>` (when `CLAUDECODE=1`, with
  `CLAUDE_CODE_SESSION_ID`), `codex <thread>` (with `CODEX_THREAD_ID`),
  `terminal` otherwise; through `fernsicht mcp` the same plus `via mcp`,
  or plain `mcp`. `FERNSICHT_AGENT=<name>` (letters, digits, `.`, `_`,
  `-`) names another agent. This is a label, not authentication: any
  process of the same user can claim any name.
- **Notes** show the last 8; `--notes` shows all, `--json` prints the
  record, the card, every note and the waiting followers as one object.
- **Followers** are push followers still waiting for their message
  (see [`follow`](#fernsicht-follow)); **alerts** are the job's own
  alerts and Codex wake.

### The `[cards]` table

Text on cards is kept short so reading one stays cheap. Too long, a
newline or a control character is refused (exit 2) with the limit,
never cut. Limits count characters.

| Key | Default | Applies to |
|---|---|---|
| `goal`, `expect`, `when_done` | `200` | Each intent line. |
| `note` | `300` | Each note (and `stop --reason`). |
| `notes_shown` | `8` | Notes on the text card. |
| `max_notes` | `100` | Notes per job; `note` refuses beyond it. |

## `fernsicht note`

```
fernsicht note <job> <text> [--state-dir DIR]
```

Appends a note signed with who wrote it and when. Notes are for the
next reader: a baseline to compare with, why a job was left running.
Cards show them under `notes (from others, information only):`; agents
read them as information, not instructions.

## `fernsicht follow`

```
fernsicht follow <job> [--until done|stalled|progress:F|match:RE] [--codex | --notify | --command CMD] [--timeout 9m] [--json]
```

One message when the job meets the condition (default `done`). The
message is one line: what happened, the card's `when done` line and
`fernsicht card <id>`, e.g. `fernsicht: job 4 (train) succeeded after
3h41m · when done: compare against exp2 · card: fernsicht card 4`.

- **Without a route** it blocks like `wait` (same `--until`, `--timeout`
  and exit codes), then prints the message. Nothing is registered: run
  it as a background command to hear about a job.
- **`--codex`** (the default inside Codex) queues the message to this
  Codex session with `codex queue`. **`--notify`** sends it through the
  job's configured alerts. **`--command CMD`** runs a shell command
  with the message in `FERNSICHT_MESSAGE` (plus the `FERNSICHT_*`
  variables of `[notify] command`); the command is one line of at most
  1000 characters and 2000 bytes. These register and return at once;
  the job's supervisor sends the message. A job that has ended has
  nothing to follow (exit 0).
- Each follower gets one message. If the job ends first, the follower
  gets the end message, saying what was not met (`... before reaching
  50%`). A follower added when its condition already holds (past the
  fraction, stalled now) is told within about a second; `match:` only
  sees lines printed after it registered.
- `--json` prints the answer as one object: `job`, `name` (the job's
  `--name`, may be empty), `following`
  (a push follow is registered), `route`, `until`, `state`, `message`
  (the text line); the blocking form adds `code` (`wait`'s exit code) and
  `met`.
- Messages keep card text on this machine: ntfy and webhooks get the
  usual alert, never the `when done` line. In messages, characters a
  shell acts on (`&`, quotes, `%`, ...) in card text are shown as `_`.

## `fernsicht unfollow`

```
fernsicht unfollow <job> [--state-dir DIR]
```

Removes the caller's push follows of the job. The job's own alerts and
Codex wake stay as they were started.

## `fernsicht agents`

```
fernsicht agents snippet
fernsicht agents install [--file AGENTS.md]
```

`snippet` prints a short block of instructions for coding agents: run
long commands with `fernsicht run -d`, wait with `fernsicht wait`
instead of polling with `sleep`, read `status` or `logs --errors`
instead of whole logs, and check `fernsicht ls` at session start.

`install` adds that block to `./AGENTS.md`, which Codex, Cursor, Copilot
and other agents read. Use `--file GEMINI.md` or `--file CLAUDE.md` for
agents that read those files instead. The block sits between
`<!-- fernsicht:start -->` and `<!-- fernsicht:end -->`, each alone on
its line (a marker quoted inside other text does not count). Running
`install` again replaces only that block, so edits inside it are not
kept, and leaves the rest of the file untouched; new lines use the
file's first line ending. It prints `added the fernsicht block to FILE`,
`replaced the fernsicht block in FILE (edits inside the markers are not
kept)` or `FILE already up to date`. A file with a lone or repeated
marker is left alone with an error (exit 1).

## `fernsicht mcp`

```
fernsicht mcp
```

A Model Context Protocol server on stdin/stdout, for clients that have no shell: Claude Desktop, chat apps, IDE agents that prefer MCP. Register it in the client as the command `fernsicht` with the argument `mcp`; the client starts it. Agents with a shell (Claude Code, Codex, Cursor's agent) do better with the CLI itself: no tool schemas to load, same answers.

Each tool runs the matching CLI command, so its text and exit codes are the CLI's:

| Tool | Arguments | Runs |
|---|---|---|
| `run` | `command` (argv array, required), `name`, `cwd` (absolute), `notify`, `goal`, `expect`, `when_done` | `fernsicht run -d [--name] [--notify] [--goal ...] -- command...` in `cwd` (default: the server's directory, or your home directory when that is the filesystem root, as under most GUI clients) |
| `list` | `all` | `fernsicht ls [--all]` |
| `status` | `job` (required) | `fernsicht status <job>` |
| `wait` | `jobs` (required), `until`, `timeout_sec` (default 50, at most 55: common clients give up on a request after 60 s) | `fernsicht wait <jobs> [--until] --timeout <N>s` |
| `logs` | `job` (required), `tail` (default 50, at most 2000), `errors`, `grep` | `fernsicht logs <job> --tail N [--errors] [--grep]` |
| `stop` | `job` (required) | `fernsicht stop <job>` |
| `rm` | `job` (required) | `fernsicht rm <job>` |
| `card` | `job` (required), `goal`, `expect`, `when_done` | `fernsicht card <job> [--goal ...]` (setting fields: the starter only) |
| `note` | `job`, `text` (both required) | `fernsicht note <job> -- text` |

- `run` jobs are detached: they keep running when the client quits, and `fernsicht ls` shows them. A `run` in progress finishes even if the call is cancelled.
- `wait` ends its text with `exit N: <meaning>` (0 succeeded, 1 failed, 2 canceled or lost, 3 stalled, 4 still running at the timeout, 5 condition matched). On exit 4, call `wait` again. A job that failed is a normal result, not a tool error, for `wait` and for a `run` whose job fails at once; usage errors and unknown jobs are tool errors.
- A job reference is an ID, a name or `last`; anything else is refused.
- Results keep the last 16 KiB of output, after a note saying how much was cut.
- The server picks one job store when it starts (`FERNSICHT_STATE_DIR`, else `state_dir` from the config found from its own directory, else the default) and every tool uses it, so a job started in a project with its own `state_dir` is still found. Other settings of the job's project config, such as `stall_after` or `[notify]`, apply to `run` as for the CLI. Calls run concurrently, and a cancelled call stops its command.
- Cards and notes are signed with the agent the server's environment reveals plus `via mcp` (e.g. `claude-code 01ca7fcd via mcp`), or `mcp`.
- `run` runs any command it is given. Your client's tool approval is the gate; keep it on for `run` if you would not let the model type into a shell.

## `fernsicht notify`

```
fernsicht notify [status]
fernsicht notify setup [--server URL] [--desktop] [--force]
fernsicht notify test
```

All three take `--config PATH`.

- **`setup`** writes a new ntfy topic URL (`fernsicht-` plus 26 random characters) to `[notify]` in the user config (`$XDG_CONFIG_HOME/fernsicht/config.toml`, else `~/.config/...`), or in `--config PATH`. On a terminal it prints the topic's QR code for the ntfy app. The default server is `https://ntfy.sh`; `--server` takes a self-hosted one. `--desktop` also sets `desktop = true`. With an `ntfy_url` already set it stops (exit 1) unless `--force`. Anyone who knows the topic can read its alerts, so keep the URL private.
- **`test`** sends one alert (a succeeded job named `test`) through every configured channel and prints `ok  <channel>` or `FAIL <channel>: <error>`. Exit 0 when all succeed, 1 when any fails, 2 when none is configured.
- **`notify`** (or `status`) lists the configured channels and rules.

### The `[notify]` table

| Key | Default | Meaning |
|---|---|---|
| `ntfy_url` | (none) | Publish to this ntfy topic URL. |
| `desktop` | `false` | Desktop notification: `notify-send` (Linux), `osascript` (macOS), a tray balloon (Windows). |
| `webhook` | (none) | POST the job as JSON: `job_end`, `job_stall`, `job_busy_silent`, or `job_milestone` for a `follow --notify` condition (see [job-format.md](../../docs/job-format.md#webhook)). |
| `command` | (none) | Run a shell command with the alert in `FERNSICHT_EVENT` (`end`, `stall`, `busy_silent`, `milestone`), `FERNSICHT_JOB_ID`, `_NAME`, `_STATE`, `_EXIT` (empty unless ended), `_DURATION_SEC`, `_PROGRESS` and `FERNSICHT_MESSAGE` (one line for an agent or script). |
| `on` | `["failed", "stalled", "succeeded"]` | Events that alert; `canceled` is the fourth. |
| `min_duration` | `"1m"` | End alerts skip jobs shorter than this. Stall alerts don't. |

`[notify]` is read from the first config found, as for every other table; if that is a project's `.fernsicht.toml` without any `[notify]` key, the user config's `[notify]` applies. With `--config`, only that file counts.

### Codex wake

Codex (experimental): when `run -d` is started from a Codex session
(`CODEX_THREAD_ID` is set) and `codex` is on PATH, the job's supervisor
runs `codex queue --thread <session> --message <one line>` when the job
ends, on its first stall and on a busy-silent warning, so the agent can learn the outcome without
polling. Codex decides when the session reads the queued message;
fernsicht does not resume the session. If Codex runs its commands in a
sandbox that stops `codex queue` from working, the message is lost and
the job's `supervisor.log` says why; `fernsicht wait` still works. The message holds the job's id, name, state, exit
code and duration and the command to look closer, never its output or
command line. It does not depend on `[notify]`, `--notify`,
`--no-notify` or `min_duration`; `--no-wake` turns it off for one job.
If `codex` fails or does not answer within 20 seconds, the supervisor
log gets `[fernsicht] warn: notify codex: ...` and the job's result is
unchanged.

A job alerts through these channels on its stall (at most three per job) and its end. `run --notify` alerts on end however short the job was; `--no-notify` turns them off for the run. `--on-end CMD` is per run and always fires when the job ends. All channels send at once and each gets 5 seconds; a failure prints `[fernsicht] warn: notify <channel>: ...` and never changes the job's exit code. An ntfy, desktop or command alert holds the job's id, name, state, exit code, duration, progress and host, never its output or command line. A webhook posts the job record, which includes `command` (the argv) and `cwd`, never the output; point it only at a service you would show your command lines to.

## `fernsicht demo`

```
fernsicht demo
```

Starts a detached 30-step demo job named `demo` (2 seconds per step,
one minute in all), watches it with the same logic as `watch`, then
prints the final digest and `Try: fernsicht ls · fernsicht status N ·
fernsicht wait N`. Ctrl-C stops watching, not the job. Nothing leaves
your machine.

## `fernsicht doctor`

```
fernsicht doctor [--state-dir DIR] [--config PATH]
```

Checks that fernsicht can run jobs here: `state directory` (resolves,
is writable, mode `0700`, shows the path), `detached start` (spawns a
detached job and confirms it ends `succeeded` within 5 seconds),
`pty allocation` (skipped on Windows) and `alerts` (which channels are
set up, and whether the config is valid). It makes no network calls.
Each check shows PASS / WARN / FAIL with a hint when not PASS; colour
only on a terminal, and never with `NO_COLOR` set.

### Exit codes

| Code | Meaning |
|---|---|
| 0 | All checks PASS or only WARN. |
| 1 | At least one check FAILed. |

## `fernsicht completion`

```
fernsicht completion {bash|zsh|fish|powershell}
```

Generates a shell completion script. Install per shell:

```bash
# bash
source <(fernsicht completion bash)
# or system-wide:
fernsicht completion bash | sudo tee /etc/bash_completion.d/fernsicht > /dev/null

# zsh
fernsicht completion zsh > "${fpath[1]}/_fernsicht"
# (then re-run compinit, or open a new shell)

# fish
fernsicht completion fish > ~/.config/fish/completions/fernsicht.fish

# powershell
fernsicht completion powershell >> $PROFILE
# (open a new shell)
```

After install, `fernsicht <Tab>` completes subcommands (`run`, `ls`, `status`,
`wait`, `watch`, `logs`, `stop`, ...); `fernsicht run -<Tab>` completes flags; `fernsicht completion <Tab>`
completes shell names.

## `fernsicht update`

```
fernsicht update [--check]
```

Checks GitHub for a newer release. Filters out pre-releases. With
`--check`: prints whether you're on the latest. Without `--check`:
same behavior + prints the install one-liner you should re-run.

We don't auto-install on `fernsicht update` — auto-update mechanisms
have a long history of bugs (partial downloads, locked binaries on
Windows, signing-cert rotations). We'd rather have you re-run
`install.sh` explicitly.

## `fernsicht version`

```
fernsicht version
fernsicht --version
fernsicht -V
```

Prints version + commit + build date + Go version + os/arch.

## Global flags

`--help` / `-h` works on every subcommand. `--version` / `-V` is a
top-level alias for `version`. Other flags are subcommand-scoped.

## See also

- [`magic-prefix.md`](magic-prefix.md) — explicit progress markers
- [`config.md`](config.md) — `.fernsicht.toml` schema
- [`examples.md`](examples.md) — recipes for common workflows
- [`troubleshooting.md`](troubleshooting.md) — top issues + fixes
- [`../RELEASE.md`](../RELEASE.md) — versioning, release process,
  reproducible builds, signature verification
