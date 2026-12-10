# Changelog

All notable changes to **Fernsicht** are recorded here. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and
the project follows [Semantic Versioning](https://semver.org/).

This file covers the repo as a whole: the CLI, the website, and
anything else not tied to a specific SDK. Per-SDK changelogs live in
their own files because they release on independent tag namespaces:

- **CLI** — this file
- **Python SDK** — [`publishers/python/CHANGELOG.md`](publishers/python/CHANGELOG.md)

## [Unreleased] — cli/v1.0.0

Not released yet. 1.0 ships when the redesign is complete.

- **License: Apache-2.0.** Fernsicht moves from AGPL-3.0 (with a commercial
  option) to Apache-2.0. Releases up to 0.1.x remain under AGPL-3.0.

Fernsicht 1.0 is a new tool under an old name: a local supervisor for
long-running commands, built for coding agents and the people who run
them. You (or your agent) start a command as a job; later you, a script,
another agent or a new session learn whether it finished, failed or got
stuck, and you can be alerted on your phone. Job state is plain files
under the state directory; nothing leaves your machine except the alerts
you set up.

### Added

- **Install with pip, uv or pipx**: the `fernsicht` wheels carry the
  binary, so `pip install fernsicht` (or `uv tool install fernsicht`,
  `uvx fernsicht`) installs the CLI. `fernsicht mcp` is listed in the
  MCP registry as `io.github.MuteJester/fernsicht` (`server.json`).
- **Windows on ARM**: a `fernsicht-windows-arm64.exe` binary, a
  `win_arm64` wheel and Scoop `arm64`; `install.ps1` picks it.
- **Jobs.** Every `fernsicht run` records a job (state, progress, ETA,
  error lines, output) under the state directory, mode `0700`, files
  `0600`. `run -d` (`--detach`) runs it under a detached supervisor and
  returns; `--name` names it.
- **Stuck or busy.** A job with no progress bar below 100% is stalled
  only when its output stops for the stall window and its processes'
  CPU stays idle; a quiet job still computing is `busy` (`cpu_busy_at`, `busy`
  in `job.json`) and its digest says `quiet for 25m, CPU busy`.
  Busy but silent past `[jobs] busy_silent_after` (default 1h) is a
  warning, `BUSY, SILENT`, with one alert (`job_busy_silent`, event
  `busy_silent`): maybe a hang that spins a core. Still not a stall.
- **Job cards.** Every job has a card: who started it (Claude Code,
  Codex, a terminal, MCP), when, from which git commit, its CPU and
  memory use, and the starter's `--goal`, `--expect` and `--when-done`
  (`run` flags). `fernsicht card` shows it; `fernsicht note` leaves a
  signed note; `stop --reason` records why. Text limits live in
  `[cards]` (200 characters per line, 300 per note, 100 notes).
- **`fernsicht follow`**: one message when a job ends, stalls, reaches a
  fraction or prints a matching line. Blocking (like `wait`), or pushed
  by the job's supervisor to a Codex session (`--codex`), your alerts
  (`--notify`) or a command (`--command`, `FERNSICHT_MESSAGE`);
  `unfollow` cancels. `job.json` gains `cpu_percent`, `rss_bytes` and
  `rss_peak_bytes`; `status` shows the goal and `wait` the when-done
  step.
- **Codex wake** (experimental). A `run -d` job started from a Codex
  session runs `codex queue` to message that session when it ends,
  first stalls or turns busy-silent; `--no-wake` turns it off.
- **New commands:** `ls`, `status`, `wait`, `watch`, `logs`, `stop` and
  `rm` (deletes jobs now; stops a running one first).
  `--json` on `ls`, `status`, `wait`, `logs`, `watch` (one object per
  milestone line), `card` and `follow`.
  A job is addressed by number, name or `last`.
- **`wait` exit codes** an agent can branch on: 0 succeeded, 1 failed,
  2 canceled or lost, 3 stalled, 4 timed out while running, 5 condition
  matched, 64 usage error or unknown job. `--until done|stalled|
  progress:F|match:REGEX`, `--timeout` (default 9m), `--any|--all`,
  `--json`.
- **Stall detection** (`--stall-after`, floor 10m) and **lost-job
  detection** (a vanished supervisor is reported as `lost`).
- `FERNSICHT_STATE_DIR`, `--state-dir` and `[jobs]` in `.fernsicht.toml`
  (`state_dir`, `stall_after`, `retention_days`, `log_cap_mb`,
  `error_patterns`). Finished jobs are pruned after 30 days; logs are
  capped at 50 MB.
- `run --error-pattern`.
- **`fernsicht mcp`**, a stdio MCP server for clients without a shell
  (Claude Desktop, chat apps): tools `run`, `list`, `status`, `wait`,
  `logs`, `stop`, `rm`, `card` and `note`, each running the matching CLI command. Results are
  capped at 16 KiB; `wait` defaults to 50 s.
- **Alerts.** `fernsicht notify setup` creates a private ntfy topic and
  shows its QR code; `notify test` and `notify` (status). `[notify]` in
  the config sets ntfy, desktop, webhook and command channels, the
  events (`on`, default failed, stalled, succeeded) and `min_duration`
  (default 1m). `run --notify`, `--no-notify` and `--on-end CMD`. The
  webhook also posts `job_stall`. Alerts never carry output; only the
  webhook carries the command line (in the job record).
- `run` returns when the command exits even if a background child keeps
  its output open: once the command has exited and its output has been
  quiet for 2 s (30 s at most), fernsicht stops reading it, so later
  output from such a child is neither shown nor recorded.
- **`demo`** starts a detached one-minute demo job and watches it.
- **`doctor`** checks only what you can act on: the state directory,
  detached start, pty allocation and the alert setup.
- Windows CI job (`windows-latest`) for the internal packages and
  detached start.
- Shell completion for all four shells covers every new command.
- `docs/job-format.md`: the contract of the on-disk job format.
- The wrapped command sees `FERNSICHT_JOB=<job id>` in its environment
  (replacing any inherited value), so SDKs and scripts know they are
  supervised and may print `__fernsicht__` lines. The Python SDK
  1.0.0 relies on it.

- `run -d --json` prints the job record, the same object `status --json`
  prints.

- **The job store is stable across folders and prunes.** A relative
  `[jobs] state_dir` is relative to the config file that sets it, `~`
  means the home directory, and a job number is never given out twice.
- **Alerts keep secrets out of logs.** A failing webhook is reported by
  its host only, as ntfy already was by its server.

### Changed

- `--help` / `-h` on every subcommand prints its usage and flags and
  exits 0.
- When `wait` returns 3 on its default condition, the digest ends with
  `hint: fernsicht wait N --until done keeps waiting through stalls`.
- The default job label is the command collapsed onto one line, so a
  multi-line `python -c "..."` no longer breaks `ls`.
- An invalid `__fernsicht__` line is warned about and never stops the
  job.

### Removed

- Everything from the 0.1 live-viewer product: the signaling server,
  the browser viewer and its QR code, the WebRTC bridge, the R SDK and the
  Docker image; the `url` and `magic` commands; the `run` flags
  `--server-url`, `--join-secret`, `--max-viewers`, `--share`, `--qr`,
  `--no-qr`, `--copy-url`, `--url-file`, `--no-fail-on-bridge`,
  `--label`, `--unit`, `--strict`, `--strict-magic`, `--no-magic`,
  `--no-unbuffer`, `--webhook` and `--output`; `doctor --explain`,
  `--no-color` and the error catalog. They are rejected like any
  unknown flag or command. The `[run]` config table is gone too; an old
  file that still has it loads, and the table is ignored. Use `[notify] webhook` or `--on-end`
  instead of `--webhook`, and `run -d --json` instead of
  `--output json`.

### Fixed

- A command that exited immediately could lose all of its output in
  detached jobs and in foreground runs on a terminal: the pty was closed
  before its buffered output was read. Fernsicht now drains it first
  (for at most 2 s, in case a background child keeps it open).

---

## [cli/v0.1.2] — 2026-04-20

### Fixed

- **`install.sh` + `install.ps1` both failed "latest release"
  resolution.** Both installers relied on parsing the `/releases/
  latest/download/*` redirect URL for the version tag, but GitHub
  now routes release assets via pre-signed Azure blob URLs that
  don't contain the tag name in the path. Switched both to the
  stable GitHub REST API (`/repos/.../releases/latest`) which
  returns JSON with `tag_name`. No more redirect-chain parsing.

---

## [cli/v0.1.1] — 2026-04-20

### Fixed

- `install.ps1` parse errors on Windows PowerShell 5.1 — the installer
  crashed on `[regex]::Escape(...)` and `[Environment]::...` embedded
  in double-quoted strings before it could reach the download step.
  PS 7 (pwsh) was always fine; stock Windows PowerShell now works too.

---

## [cli/v0.1.0] — 2026-04-20

First public release of the Fernsicht CLI. Wraps any command and
broadcasts progress to a shareable viewer URL over WebRTC.

### Added

- **CLI** (`fernsicht run -- <cmd>`) with auto-detection for tqdm-
  style bars, `[N/M]` brackets, `N of M` phrasing, percent progress,
  and step/epoch keywords — no code change required for most tools.
- **Magic-prefix protocol** (`__fernsicht__ …`) for unambiguous
  progress + lifecycle events from any language.
- **Custom regex patterns** via `--pattern` flag or
  `.fernsicht.toml` config file.
- **Subcommands**: `run`, `url`, `doctor`, `magic`, `completion`,
  `update`, `version`.
- **Multi-platform binaries**: linux/macOS/windows × amd64/arm64
  (windows arm64 deferred to v0.2.0), all cosign keyless-signed.
- **Docker image** (`ghcr.io/mutejester/fernsicht` primary,
  `thomask90/fernsicht` mirror; multi-arch linux/amd64 + linux/arm64).
- **Homebrew tap** + **Scoop bucket** auto-published per release.
- **CycloneDX SBOM** + **SLSA v1.0 level-3 provenance** attached to
  every GH release for supply-chain verification.
- **Reproducible builds** via SOURCE_DATE_EPOCH + `-trimpath` +
  `-buildvcs=false` + `-buildid=`. Verified in CI on every release.

### Security

- Supply-chain scanning CI: `govulncheck`, `pip-audit`, `npm audit`,
  `trivy` on Dockerfile, `osv-scanner` aggregate, `go-licenses` +
  `pip-licenses` for AGPL-compat audit.
- All third-party GitHub Actions SHA-pinned; Dependabot auto-bumps
  weekly.
- GitHub App-based cross-repo auth (no long-lived PATs) for
  Homebrew/Scoop tap PRs.
- Concurrency-grouped publish workflows prevent double-release
  races.

### Known limitations

- macOS binaries are **not Apple-notarized** in v0.1.0 — installing
  via `curl install.sh | sh` on macOS will hit Gatekeeper. Use
  `brew install MuteJester/fernsicht/fernsicht` instead (bypasses
  Gatekeeper), or run `xattr -d com.apple.quarantine
  /usr/local/bin/fernsicht` after install. See
  `cli/docs/troubleshooting.md`.
- Windows binaries are **not Authenticode-signed** — SmartScreen
  will warn on first run. Users can click "Run anyway." Revisit
  in v0.2.0 pending download metrics.
- R SDK (`publishers/r/`) is shipped from GitHub (not CRAN yet)
  and requires a separate `bridge/v0.1.0` release for its lazy
  bridge-binary download. See `cli/RELEASE.md` §"R SDK bridge-
  binary coupling" for the ship order.

---

<!--
Release-note template — copy this stanza above, replace the version,
date, and fill in whichever subsections apply. Don't leave empty
subsections; just delete them.

## [X.Y.Z] — YYYY-MM-DD

### Added / Changed / Deprecated / Removed / Fixed / Security
-->

## Prior to v0.1.0

See the [GitHub Releases](https://github.com/MuteJester/Fernsicht/releases)
page for pre-launch history. The first structured entry in this file
will be v0.1.0.
