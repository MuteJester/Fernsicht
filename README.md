<p align="center">
  <img src="./.github/assets/fernsight_icon_circle.png" alt="Fernsicht logo" width="140" />
</p>

<h1 align="center">Fernsicht</h1>

<p align="center">
  A local job supervisor for long-running commands, built for AI agents and humans. Start a job, check on it, get told when it ends or stalls. No server, no signup, no code changes.
</p>

<p align="center">
  <a href="https://app.fernsicht.space">Live App</a>
  ·
  <a href="https://github.com/MuteJester/Fernsicht/issues">Report an Issue</a>
  ·
  <a href="https://ko-fi.com/fernsicht">Support on Ko-fi</a>
</p>

<p align="center">
  <a href="https://github.com/MuteJester/Fernsicht/actions/workflows/ci.yml"><img src="https://github.com/MuteJester/Fernsicht/actions/workflows/ci.yml/badge.svg" alt="CI status" /></a>
  <a href="https://pypi.org/project/fernsicht/"><img src="https://img.shields.io/pypi/v/fernsicht?color=3776ab&label=pypi" alt="PyPI version" /></a>
  <a href="https://pypi.org/project/fernsicht/"><img src="https://img.shields.io/pypi/dm/fernsicht?color=3776ab&label=pypi%20downloads" alt="PyPI downloads" /></a>
  <a href="https://github.com/MuteJester/Fernsicht/releases/latest"><img src="https://img.shields.io/github/v/release/MuteJester/Fernsicht?include_prereleases&label=release" alt="Latest release" /></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue" alt="License: AGPL-3.0" /></a>
</p>

<p align="center">
  <img src="./.github/assets/screenshots/desktop-progress-65.png" alt="Fernsicht viewer showing a training run in progress with elapsed time, ETA, rate, and a live progress bar" width="760" />
</p>

---

## Why Fernsicht

You (or your coding agent) kicked off a 6-hour training run, a nightly ETL, or a long bioinformatics pipeline. You want to know whether it's still alive, how far along it is and whether it got stuck — without babysitting a terminal and without instrumenting your code.

Fernsicht runs the command you already run as a local job and records its progress (%, ETA, rate), its output and how it ended.

- **Built for agents and humans.** `fernsicht run -d` starts a job in the background and returns; `fernsicht wait` blocks until it ends or stalls and exits with a stable code (0 succeeded, 1 failed, 3 stalled, ...); `fernsicht ls` lists every job.
- **Stall detection.** A job whose progress stops advancing, or whose output goes quiet, is reported as stalled instead of silently eating your night.
- **No code changes.** `fernsicht run -- your-command` auto-detects tqdm bars and `[n/N]`, `N/M`, `N of M`, `Epoch n/N` and percent progress lines.
- **No server, no signup, no telemetry.** Job state is plain files on your machine; nothing leaves it unless you pass `--webhook`.

## Quick Start

<details open>
<summary><b>CLI — wraps any command, in any language</b></summary>

### 1. Install

**macOS / Linux**
```bash
curl -fsSL https://github.com/MuteJester/Fernsicht/releases/download/cli/v0.2.0/install.sh | VERSION=cli/v0.2.0 sh
```

**Windows (PowerShell)**
```powershell
$env:VERSION = "cli/v0.2.0"; irm https://github.com/MuteJester/Fernsicht/releases/download/cli/v0.2.0/install.ps1 | iex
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

### 2. Wrap your loop
```python
import time
from fernsicht import blick  # "blick": German for glance — a companion to "Fernsicht" (far view)

for _ in blick(range(100), desc="Training"):
    time.sleep(0.1)
```
</details>

<details>
<summary><b>R SDK</b></summary>

### 1. Install

Requires a working C toolchain (Rtools on Windows, Xcode CLT on macOS, build-essential on Linux).

```r
remotes::install_github("MuteJester/Fernsicht", subdir = "publishers/r")
```

### 2. Wrap your loop
```r
library(fernsicht)

result <- blick(1:100, function(i) {
  Sys.sleep(0.1)
  i * 2
}, label = "Training")
```
</details>

The Python and R SDKs still target the 0.1 viewer: after starting your loop they print a shareable viewer URL. The CLI no longer uses a viewer or a server.

## The SDK viewer

With the Python or R SDK, the viewer is responsive and designed for glanceability on a phone, tablet or second monitor. Bookmark a room URL and it keeps working for the life of the run.

<p align="center">
  <img src="./.github/assets/screenshots/mobile-progress.png" alt="Fernsicht viewer on a phone showing live training progress" width="280" />
</p>

## Progress Data

Each update the SDK viewer receives includes:

| Field | Example | Description |
|-------|---------|-------------|
| Fraction | `0.4523` | 0.0 to 1.0 |
| Elapsed | `12.3s` | Time since start |
| ETA | `~15s` | Estimated time remaining |
| Count | `452 / 1,000` | Items completed / total |
| Rate | `36.7 it/s` | Items per second |
| Unit | `it`, `epochs`, `files` | Customizable label |

## Self-Hosting

Fernsicht is AGPL-3.0 and fully self-hostable. The CLI needs no server at all; point the Python or R SDK at your own signaling endpoint:

```bash
export FERNSICHT_SERVER_URL="https://your-signal-domain"
```

## Repository Layout

```text
cli/             Go CLI — local job supervisor: `fernsicht run -d -- <command>`, `wait`, `ls`
bridge/          Go bridge used by the SDKs
frontend/        Viewer web app → app.fernsicht.space
publishers/
  python/        Python SDK (pip install fernsicht)
  r/             R SDK (remotes::install_github(...))
```

## Community & Support

- Bugs, feature requests, recipes — [github.com/MuteJester/Fernsicht/issues](https://github.com/MuteJester/Fernsicht/issues)
- Security disclosures — see [`SECURITY.md`](SECURITY.md)
- Enjoying Fernsicht? **[Buy us a coffee on Ko-fi](https://ko-fi.com/fernsicht)** — every tip helps us keep building.

## License

Fernsicht is dual-licensed:

- **Open source — [AGPL-3.0](./LICENSE).** Free for open-source projects, research, and personal use. If you modify Fernsicht, or integrate it into your own software (e.g., via the Python or R SDK), and then distribute or network-expose the combined work, that work must also be licensed under AGPL-3.0.
- **Commercial license.** For closed-source products, SaaS that can't publish source, or any situation where AGPL-3.0 doesn't fit — reach out for commercial terms.

Licensing questions: **thomas.konstat@gmail.com**.
