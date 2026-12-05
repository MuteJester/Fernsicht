# Fernsicht job format

Contract for the on-disk job store written by `fernsicht run` and read by `ls`, `status`, `wait`, `watch`, `logs`, `card` and `stop`. **Schema 1; fields are only ever added.** Readers must ignore unknown fields.

## State directory

Resolution order (first match wins):

1. `--state-dir`
2. `FERNSICHT_STATE_DIR`
3. `[jobs] state_dir` in `.fernsicht.toml`
4. `$XDG_STATE_HOME/fernsicht`
5. `~/.local/state/fernsicht` (Windows: `%LOCALAPPDATA%\fernsicht`)

Directories are mode `0700`, files `0600`. Jobs live in `<state>/jobs/<id>/`.
`<state>/last-id` holds the highest job ID given out, so an ID is never
reused after its job is pruned.

## Job IDs and names

- ID: positive integer, allocated by atomic `mkdir` of `jobs/<max+1>` (retry on `EEXIST`, up to 1000 attempts); safe for concurrent writers, including NFS.
- Name: `^[A-Za-z][A-Za-z0-9._-]{0,63}$`, and not `last`. Never all digits.
- Job reference: all digits = ID; `last` = highest ID; otherwise newest job with that name. Unknown = not found.

## Job directory layout

| File | Purpose |
|---|---|
| `job.json` | Current record. Atomic tmp+rename; writes at most 1/s (forced on start/finish). |
| `events.jsonl` | Append-only event log, one JSON object per line. |
| `output.log` | Head of committed output, up to cap/2 (default cap 50 MB). |
| `output.tail.<firstLine>.log` | Later segments of up to cap/4 each; `<firstLine>` is the line number of the segment's first line. At most 2 kept. |
| `supervisor.log` | Supervisor diagnostics. |
| `seen` | Marker: a terminal result has been shown to a reader. |
| `stop` | Marker: stop requested. |
| `card.json` | The job's card (below). Written by `run` at start, changed by `card --goal ...` (its starter). Atomic tmp+rename. |
| `notes.jsonl` | Notes, one per line: `{"at", "by", "text"}`. Appended by `note` and `stop`. |
| `followers.jsonl` | Follow registrations, one per line: `{"at", "by", "route", "target", "until", "removed"}`. The current set is the replay: a `removed` line drops earlier lines with the same `by`, `route` and `target`. |
| `delivered.jsonl` | Followers that got their message: `{"at", "key"}`. Written by the supervisor, so a follower is told once. |

Appended lines are each under 4 KB, so concurrent appends on a local filesystem do not interleave. A line that does not parse is skipped.

### `card.json`

| Field | Type | Meaning |
|---|---|---|
| `goal`, `expect`, `when_done` | string | The starter's intent, one line each (limits in `[cards]`, default 200 characters). Omitted when empty. |
| `started_by` | object | `{"kind", "session", "via_mcp"}`: `kind` is `claude-code`, `codex`, `terminal`, `mcp` or `FERNSICHT_AGENT`; `session` the agent's session or thread id. A label from the environment, not authentication. |
| `started_at` | time | When the job started. |
| `git_branch`, `git_commit`, `git_dirty` | string, string, bool | The job's folder at start; omitted outside a git repository. |
| `alerts` | string | Summary of the job's alerts and Codex wake, for display. |

`by` in notes and followers has the same shape as `started_by`. A follower's `route` is `codex` (`target`: the thread id), `notify` or `command` (`target`: the shell command); `until` is `done`, `stalled`, `progress:F` or `match:REGEX`. No URL or topic is ever written to these files.

Committed log lines are ANSI-stripped, `\r` redraws collapsed to the final state, and invalid UTF-8 / NUL replaced with U+FFFD. Readers insert a line `[fernsicht: N lines omitted]` where the middle was dropped.

## `job.json` fields

"Supervisor" = written by the supervising process. "Read-time" = computed when read (by `Assess`, or for `seen` and `stop_requested` from the marker files); never trusted from disk and not persisted as authoritative.

| Field | Type | Source | Meaning |
|---|---|---|---|
| `schema` | int | supervisor | Always `1`. |
| `id` | int | supervisor | Job ID. |
| `name` | string | supervisor | Optional user name. |
| `label` | string | supervisor | Display label; shown when `name` is empty. |
| `command` | string[] | supervisor | Wrapped command argv. |
| `cwd` | string | supervisor | Working directory. |
| `host` | string | supervisor | Hostname of the supervisor. |
| `pid` | int | supervisor | PID of the wrapped command. |
| `supervisor_pid` | int | supervisor | PID of the supervising process. |
| `state` | string | supervisor; `lost` read-time | See States. |
| `stalled` | bool | read-time | No progress/output within the stall window (running only). |
| `progress_stalled` | bool | read-time | Progress exists, is below 100%, and has not advanced within the window. |
| `stall_window_sec` | number | supervisor | Current stall window, seconds. |
| `seen` | bool | read-time | Whether the `seen` marker existed when the record was read (a reader showing a terminal result creates it afterwards). |
| `started_at` | time | supervisor | RFC 3339. |
| `ended_at` | time or null | supervisor | Set on finish. |
| `heartbeat_at` | time | supervisor | Refreshed at least every 15 s. |
| `elapsed_sec` | number | read-time | `(ended_at or now) - started_at`. |
| `progress` | object or null | supervisor | Null until the first tick. See below. |
| `last_output_at` | time or null | supervisor | Last committed output line. |
| `quiet_for_sec` | number | read-time | `now - (last_output_at or started_at)`. |
| `cpu_busy_at` | time\|null | supervisor | Last sample in which the job's processes used at least 5% of one core; null when not measured. |
| `busy` | bool | read-time | No bar below 100%, quiet past the stall window, but `cpu_busy_at` within it: computing, not stuck (running only). |
| `busy_silent_after_sec` | number | creation | From `[jobs] busy_silent_after`; omitted or 0 = never. |
| `busy_silent` | bool | read-time | `busy` and `quiet_for_sec >= busy_silent_after_sec`: a warning that a person should look; never stalled. |
| `cpu_percent` | number | supervisor | CPU use of the job's processes at the last sample, in percent of one core (0 when not measured). |
| `rss_bytes` | int | supervisor | Memory of the job's processes at the last sample. Linux: proportional set size (`/proc/<pid>/smaps_rollup`), so pages shared by forked workers count once; elsewhere the sum of resident sizes (`ps rss`; working set on Windows), which counts shared pages in each process. 0 when not measured. |
| `rss_peak_bytes` | int | supervisor | Highest `rss_bytes` sampled. |
| `exit` | object or null | supervisor | `{code:int, signal:int or null}`. |
| `error` | string | supervisor | Omitted when empty; set on spawn failure, or when a detached supervisor could not record the job (state `failed`, exit code 255; the command was not run). |
| `errors` | `{line:int, text:string}[]` | supervisor | Spotted error lines (digest shows first 3 + last 5). |
| `tail` | string[] | supervisor | Last 20 lines, each truncated to 300 chars. |
| `log_path` | string | supervisor | Path of `output.log`. |
| `log_lines` | int | supervisor | Total committed lines. |
| `log_dropped_lines` | int | supervisor | Lines dropped by the cap. |
| `stop_requested` | bool | read-time | Whether the `stop` marker existed when the record was read. |

`progress` object (all snake_case):

| Field | Type | Meaning |
|---|---|---|
| `fraction` | number | 0..1. |
| `n`, `total` | int | Item counts when known. |
| `unit` | string | Item unit. |
| `rate_per_sec` | number or null | Items/s EWMA (alpha 0.3); null when N unknown. |
| `eta_sec` | number or null | `(1 - fraction) / fraction_rate`; null until two advancing samples or when rate <= 0. |
| `source` | string | Where the tick was parsed from. |
| `task` | string | Current task label. |
| `updated_at` | time | Last time progress **advanced**. |

Rate/ETA samples are at least 1 s apart; only advancing samples update the EWMA.

## States

| State | Meaning |
|---|---|
| `starting` | Record created, command not yet started. |
| `running` | Command started (`Started(pid)`). |
| `succeeded` | Terminal. Exit code 0. |
| `failed` | Terminal. Non-zero exit, or spawn failure. |
| `canceled` | Terminal. Stop requested or canceled. |
| `lost` | Read-time only; the supervisor vanished. |

Terminal: `succeeded`, `failed`, `canceled` (and `lost` as seen by readers).

### Finish (supervisor); first matching row wins

| Condition | State | Exit |
|---|---|---|
| spawn error | `failed` | code 254, `error` = message |
| `stop` marker or canceled | `canceled` | as returned |
| exit code 0 | `succeeded` | 0 |
| otherwise | `failed` | as returned |

Finish also sets `ended_at`, appends an `end` event, closes the log and force-writes `job.json`.

### Assess (read-time, on a copy)

- If state is `starting` or `running`, the job becomes `lost` when either holds:
  - `host` equals the reader's host and the supervisor PID is not alive (check skipped when `supervisor_pid <= 0`);
  - `now - heartbeat_at > 2 min`.
- If state is still `running`, with `window = stall_window_sec`:
  - `progress_stalled = progress != null && progress.fraction < 1 && now - progress.updated_at > window`;
  - `stalled = progress_stalled`, or, when there is no progress or `progress.fraction >= 1` (the bar is complete and the job is in its tail phase), `quiet_for_sec > window`.
  - If that holds, `progress_stalled` is false (no bar below 100%) and `cpu_busy_at != null && now - cpu_busy_at <= window`, the job is computing: `stalled = false`, `busy = true`. A stalled bar below 100% stays stalled whatever the CPU does.
  - `busy_silent = busy && busy_silent_after_sec > 0 && quiet_for_sec >= busy_silent_after_sec`.
- CPU samples: the supervisor sums the CPU time of the command's process tree (on unix also its process group; on Linux and BSD also the time of reaped children, which macOS does not expose, so there a shell loop of short commands counts only while they run) every `--stall-after / 4` (the window's floor, so the period is fixed at start), between 250 ms and 15 s, and sets `cpu_busy_at` when a sample used at least 5% of one core. If sampling fails it warns once and stops; stall detection then uses output and progress alone.
- Terminal states are never stalled.
- Stall window: `max(--stall-after floor (default 10m), 5 x p90 of the last 50 intervals between advancing ticks)`; the floor when fewer than 5 intervals.

## Events (`events.jsonl`)

Fields (snake_case, omitempty): `t` (time), `type`, `fraction`, `n`, `total`, `line`, `text`, `label`, `state`, `exit_code`.

| Type | Emitted when |
|---|---|
| `start` | Command started. |
| `progress` | Fraction advanced >= 0.01 since the last progress event, or >= 30 s passed and it advanced at all. |
| `task_start` | Task-start lifecycle line (`label`). |
| `task_end` | Task-end lifecycle line. |
| `error` | A line matched an error pattern (`line`, `text`). |
| `stall` | Transition not-stalled to stalled. |
| `resume` | Transition stalled to not-stalled. |
| `busy_silent` | The job first turned busy-silent (at most once per job). |
| `end` | Job finished (`state`, `exit_code`). |

## Webhook

`webhook` in `[notify]` POSTs JSON:

```json
{"event": "job_end", "job": { ...the job.json fields... }}
```

- `event` is `job_end` when the job finishes, `job_stall` when it turns stalled (at most three per job), `job_busy_silent` once when a busy job has printed nothing for `busy_silent_after`, or `job_milestone` when a `follow --notify` condition (a progress fraction or an output line) is met.
- No card text (goal, expect, when done, notes) is ever sent.
- `job` is the record at that moment, **without `tail` and `errors`**: an alert never carries the command's output. It does include `command` (the argv) and `cwd`.
- One POST, no retries, 5 s timeout. Fields are only ever added.

## `wait` exit codes

| Code | Meaning |
|---|---|
| 0 | succeeded |
| 1 | failed |
| 2 | canceled or lost |
| 3 | stalled |
| 4 | timed out while still running |
| 5 | condition matched |
| 64 | usage error or unknown job |

`run` keeps its own table (see `cli/docs/cli.md`): 0..127 mirrored, 128+N signal, 254 spawn failure, 255 recording unavailable under `-d` or `--digest`.

## Defaults

| Setting | Value |
|---|---|
| `--stall-after` floor | 10m |
| `wait --timeout` | 9m |
| log cap | 50 MB |
| retention | 30 days |
| heartbeat | 15 s |
| lost after | 2 min without heartbeat |
| `job.json` writes | at most 1/s |
| errors in digest | first 3 + last 5 |
| `tail` in record | 20 lines |
| digest/JSON line truncation | 300 chars |
