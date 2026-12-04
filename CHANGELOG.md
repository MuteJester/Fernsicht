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

Fernsicht is now a local, serverless job supervisor. You start a command
as a job, then you, a script or a coding agent can check on it later.
There is no signaling server, no viewer page and no QR code: job state
is plain files under the state directory, and nothing leaves your
machine except the alerts you set up. No accounts, no telemetry, no server.

### Added

- **Jobs.** Every `fernsicht run` records a job (state, progress, ETA,
  error lines, output) under the state directory, mode `0700`, files
  `0600`. `run -d` (`--detach`) runs it under a detached supervisor and
  returns; `--name` names it.
- **New commands:** `ls`, `status`, `wait`, `watch`, `logs` and `stop`.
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
  `logs` and `stop`, each running the matching CLI command. Results are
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
- **`doctor`** checks the state directory and detached start instead of
  the network. Error codes `E060` (state directory not writable) and
  `E061` (no such job).
- Windows CI job (`windows-latest`) for the internal packages and
  detached start.
- Shell completion for all four shells covers every new command.
- `docs/job-format.md`: the contract of the on-disk job format.
- The wrapped command sees `FERNSICHT_JOB=<job id>` in its environment
  (replacing any inherited value), so SDKs and scripts know they are
  supervised and may print `__fernsicht__` lines. The Python SDK
  1.0.0 relies on it.

### Changed (breaking)

Scripts that read the 0.1 machine-readable output need updating:

- **Webhook payload.** 0.1 posted
  `{"event":"session_end","session":{"room_id","viewer_url","label","started_at","ended_at","duration_sec","max_viewers"},"wrapped":{"command","exit_code","killed_by_signal"}}`.
  1.0 posts `{"event":"job_end","job":{...}}`, where `job` is the final
  job record (the fields of `job.json`, see `docs/job-format.md`)
  without `tail` and `errors`: an alert never carries the command's
  output. Mapping: `session.label` → `job.label` (or `job.name`),
  `session.started_at` / `ended_at` → `job.started_at` / `ended_at`,
  `session.duration_sec` → `job.elapsed_sec`, `wrapped.command` (a
  string) → `job.command` (an argv array), `wrapped.exit_code` →
  `job.exit.code`, `wrapped.killed_by_signal` → `job.exit.signal`.
  `room_id`, `viewer_url` and `max_viewers` are gone; `job.state`
  (`succeeded`, `failed`, `canceled`) and `job.id` are new.
- **`--output json` events.** `session_open`
  (`room_id`, `viewer_url`, `ts`) → `job_start` (`id`, `name`, `dir`,
  `ts`); `session_close` (`exit_code`, `duration_sec`,
  `viewer_count_max`, `ts`) → `job_end` (`id`, `state`, `exit_code`,
  `duration_sec`, `ts`). `tick` is unchanged. `run -d --output json`
  prints exactly one line: `job_started` (`id`, `name`, `dir`), or
  `job_end` (`id`, `name`, `dir`, `state`, `exit_code`,
  `duration_sec`) when the job ended inside the startup window.

### Changed

- `--help` / `-h` on every subcommand prints its usage and flags and
  exits 0.
- When `wait` returns 3 on its default condition, the digest ends with
  `hint: fernsicht wait N --until done keeps waiting through stalls`.
- The default job label is the command collapsed onto one line, so a
  multi-line `python -c "..."` no longer breaks `ls`.
- Docker image: no bridge module, runs as an unprivileged user with
  `FERNSICHT_STATE_DIR=/state`.
- The CLI is a self-contained module and no longer depends on `bridge/`.

### Removed

- **The signaling server and the viewer.** `fernsicht url` now prints
  `fernsicht url was removed in 1.0; use: fernsicht ls` and exits 2.
- Flags `--server-url`, `--join-secret`, `--max-viewers`, `--share`,
  `--qr`, `--no-qr`, `--copy-url`, `--url-file` and
  `--no-fail-on-bridge`. They are still accepted with a warning so old
  scripts keep working. The config keys `qr`, `default_label` and
  `rate_limit_ticks_per_sec` are accepted and ignored.
- `run --strict` no longer concerns a bridge: it exits 255 when the job
  cannot be recorded (exit 200 is gone).
- The `doctor` DNS, TCP, TLS, `/healthz` and proxy checks, the QR code
  renderer and the viewer-URL banner.
- From the repo: the R SDK (`publishers/r/`), the WebRTC bridge module (`bridge/`), `PROTOCOL.md`,
  `BRIDGE_PROTOCOL.md`, the browser viewer (`frontend/`, replaced by a
  static page in `site/`) and the `bridge-release` workflow.

### Fixed

- A command that exited immediately could lose all of its output in
  detached jobs and in foreground runs on a terminal: the pty was closed
  before its buffered output was read. Fernsicht now drains it first
  (for at most 2 s, in case a background child keeps it open).

### Deprecated

- Error codes `E001`-`E019` and `E040`-`E049` belonged to the removed
  server. They stay in the catalog (codes are stable) as "deprecated in
  1.0: Fernsicht no longer uses a server" and are no longer emitted.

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
