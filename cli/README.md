# fernsicht CLI

Run a long command, often one your coding agent starts, as a job that
outlives the session: you and the next session can check whether it
finished, failed or got stuck. No SDK, no code change, no account, no
server: a job is a directory of plain files on your machine.

```bash
fernsicht run -d --name train -- python train.py   # start it in the background
fernsicht ls                                       # every job: state, %, ETA, age
fernsicht wait train                               # block until it ends; exit code says how
```

`wait` exits 0 when the job succeeded, 1 when it failed, 2 when it was
canceled or lost, 3 when it stalled and 4 when it timed out still
running. Coding agents use it instead of a polling loop; people use
`status` and `watch` to see where a job is.

## Install

**1.0 is not released yet.** Until it ships, build from source (Go 1.26+):

```bash
go install github.com/MuteJester/fernsicht/cli/cmd/fernsicht@main
```

`go install` puts the binary in `$(go env GOPATH)/bin` (usually `~/go/bin`); if `fernsicht --version` says "command not found", add that folder to your `PATH`, e.g. `export PATH="$PATH:$(go env GOPATH)/bin"` in your shell profile.

Once 1.0 is out, pick whichever fits. Binaries exist for Linux, macOS and
Windows on x86-64 and ARM64.

**pip, uv or pipx** (the PyPI package carries the binary):

```bash
pip install fernsicht          # or: uv tool install fernsicht, pipx install fernsicht
```

**Linux / macOS** (one-liner — installer handles platform detection,
SHA256 verification, PATH guidance):

```bash
curl -fsSL https://github.com/MuteJester/Fernsicht/releases/download/cli/v1.0.0/install.sh | VERSION=cli/v1.0.0 sh
```

**Windows** (PowerShell):

```powershell
$env:VERSION = "cli/v1.0.0"; irm https://github.com/MuteJester/Fernsicht/releases/download/cli/v1.0.0/install.ps1 | iex
```

**Homebrew** (macOS / Linux):

```bash
brew tap MuteJester/fernsicht
brew install MuteJester/fernsicht/fernsicht
```

**Scoop** (Windows):

```powershell
scoop bucket add fernsicht https://github.com/MuteJester/scoop-fernsicht
scoop install fernsicht
```

### What the curl/irm installer does

The installer:

- Downloads the binary for your platform from the latest stable
  CLI release shown above.
- Verifies SHA256 against the published `SHA256SUMS`.
- Verifies the cosign signature when cosign is installed (otherwise
  warns and proceeds with SHA256 only).
- Smoke-tests the binary (`--version` returns 0) before installing.
- Installs to `/usr/local/bin/fernsicht` (Linux/macOS) or
  `%LOCALAPPDATA%\fernsicht\bin\fernsicht.exe` (Windows). Falls back
  to `~/.local/bin` if `/usr/local/bin` isn't writable.

Pin a specific version:

```bash
curl -fsSL https://github.com/MuteJester/Fernsicht/releases/download/cli/v1.0.0/install.sh | VERSION=cli/v1.0.0 sh
```

Or download the binary directly from the
[CLI release assets](https://github.com/MuteJester/Fernsicht/releases/tag/cli/v1.0.0) and
drop it on your PATH.

See [`RELEASE.md`](RELEASE.md) for full verification + reproducible-
build instructions.

## Try it

Run `fernsicht demo` to start a one-minute demo job and watch it
fill in, milestone by milestone. Then `fernsicht ls`, `fernsicht
status N` and `fernsicht wait N` work on it like on any job.

## Subcommands

| Command | What it does |
|---|---|
| `fernsicht run [-d] -- <cmd>` | Run a command as a recorded job (`-d`: detach and return). |
| `fernsicht ls` | List jobs. |
| `fernsicht status <job>` | Show a job's digest. |
| `fernsicht wait <job...>` | Block until a job ends, stalls or matches; exit code says which. |
| `fernsicht watch <job>` | Follow a job live, one line per milestone. |
| `fernsicht logs <job>` | Show a job's output (`--errors`, `--grep`, `--tail`). |
| `fernsicht stop <job>` | Stop a running job. |
| `fernsicht rm <job...>` | Delete jobs now; a running one is stopped first. |
| `fernsicht notify setup` | Alerts to your phone (ntfy), desktop, a webhook or a command. |
| `fernsicht agents install` | Teach coding agents in this project to use fernsicht (AGENTS.md). |
| `fernsicht mcp` | Serve the job commands over MCP for clients without a shell. |
| `fernsicht demo` | Run a one-minute demo job and watch it. |
| `fernsicht doctor` | Check that fernsicht works on this machine. |
| `fernsicht completion <shell>` | Generate bash / zsh / fish / PowerShell completion. |
| `fernsicht update` | Check for a newer version and show how to upgrade. |
| `fernsicht version` | Print version + build info. |

A `<job>` is its number, its `--name`, or `last`. Run any subcommand
with `--help` for its flags. Job state is local files under the state
directory (`~/.local/state/fernsicht` by default); nothing leaves your
machine except the alerts you set up.

## How progress is detected

Three tiers, each more explicit than the last:

1. **Auto-detection (Tier-1).** Built-in regex parsers recognise
   common shapes: `tqdm`-style bars, `[N/M]` brackets, `N of M`,
   `N% complete`, `Step N`, etc. Confidence locks after two matches
   in a 5s window so a single noisy line never paints a fake bar.
2. **Custom regex.** Pass `--pattern '...'` (repeatable) or define
   `[[detection.patterns]]` in `.fernsicht.toml` to teach fernsicht
   tool-specific output.
3. **Magic prefix.** Print `__fernsicht__ progress 42/100` from any
   language for unambiguous, structured progress + lifecycle events.
   See [`docs/magic-prefix.md`](docs/magic-prefix.md).

Auto-detection silently disables itself inside fullscreen TUIs
(rich, textual, ncurses) to avoid parsing cursor-redraw garbage —
use the magic prefix in those cases.

## Documentation

- [`docs/cli.md`](docs/cli.md) — full subcommand + flag reference.
- [`docs/magic-prefix.md`](docs/magic-prefix.md) — explicit progress protocol.
- [`docs/config.md`](docs/config.md) — `.fernsicht.toml` schema.
- [`docs/examples.md`](docs/examples.md) — recipes for common tools.
- [`docs/troubleshooting.md`](docs/troubleshooting.md) — top issues + fixes.
- [`examples/`](examples/) — runnable demos (bash pipeline, snakemake,
  pytest, docker build).

## Other ways to use Fernsicht

If you'd rather emit progress from inside your code than wrap a
command, print `__fernsicht__ progress 42/100` lines (see
[`docs/magic-prefix.md`](docs/magic-prefix.md)). The Python SDK
in [`publishers/python/`](../publishers/python/) is a thin emitter of these lines:
it prints them only when `FERNSICHT_JOB` is set, which `fernsicht run`
does for every wrapped command.

## Building locally

```bash
make build           # → dist/fernsicht (unstripped, dev)
make build-stripped  # → dist/fernsicht (production-style)
make size            # build + report binary size (release-budget gate)
make test            # go test ./...
make cross-compile   # 5-platform release-style binaries
```
