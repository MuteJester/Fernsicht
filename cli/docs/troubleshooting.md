# Troubleshooting

Top issues users hit and how to fix them. Run `fernsicht doctor`
first — it catches most environment problems automatically.

## "State directory not writable" (E060)

**Symptoms:** `run` prints `job recording unavailable`, or runs
unrecorded; `fernsicht doctor` shows `[FAIL] state directory`.

Fernsicht keeps every job as files under the state directory. Check
where it is and whether you can write there:

```bash
fernsicht doctor            # shows the resolved path
export FERNSICHT_STATE_DIR=$HOME/.fernsicht-jobs   # or pass --state-dir
```

Without `--strict`, the wrapped command still runs (its exit code is
mirrored) and fernsicht prints one warning. With `--strict`, `run`
exits 255 instead of running unrecorded.

A read-only home, a full disk, or a container user with no home
directory are the usual causes. The official Docker image sets
`FERNSICHT_STATE_DIR=/state` for this reason.

## "No such job" (E061)

`status`, `wait`, `watch`, `logs` and `stop` answer an unknown job at
once with exit 64. Check `fernsicht ls --all`, and that you use the
same state directory as the run that created the job (finished jobs
are pruned after 30 days).

## A job shows `lost`

The supervisor process vanished (killed with `kill -9`, machine
rebooted) without finishing the job: its heartbeat stopped for more
than 2 minutes, or its process is gone on this host. The wrapped
command may or may not still be running; check with `ps`. `fernsicht
wait` returns exit 2 for a lost job.

## A detached job never starts

`fernsicht doctor` has a `detached start` check that runs a one-step
detached job and expects `succeeded` within 5 seconds. If it fails,
look at `supervisor.log` in the job directory
(`<state-dir>/jobs/<id>/supervisor.log`).

## Old error codes (E001-E019, E040-E049)

These belonged to the signaling server that 1.0 removed. They stay in
the catalog as deprecated (`fernsicht doctor --explain E001`) and are
never emitted. If you still see "signaling server" errors you are
running a 0.1 binary: `fernsicht version`.

## "Wrapped command not found" (E020)

`fernsicht run -- mytool` couldn't find `mytool` on your PATH.

- Check `which mytool`.
- Use the full path: `fernsicht run -- /usr/local/bin/mytool`.
- If you're in a virtualenv: activate it first, or pass the venv's
  python directly: `fernsicht run -- ~/.venv/bin/python script.py`.

## macOS: "fernsicht cannot be opened because the developer cannot be verified"

macOS Gatekeeper rejects binaries that aren't signed with an Apple
Developer ID. Fernsicht's CLI is currently not Apple-notarized; the
binaries ARE cosign-signed (Sigstore), which Gatekeeper doesn't
recognize.

**Preferred fix: use Homebrew.** Homebrew bypasses Gatekeeper entirely
because Formula bottles are trusted by Homebrew itself:

```bash
brew tap MuteJester/fernsicht
brew install MuteJester/fernsicht/fernsicht
fernsicht --version
```

**If you must use the `curl | sh` installer** on macOS, remove the
quarantine attribute after installation:

```bash
curl -fsSL https://github.com/MuteJester/Fernsicht/releases/download/cli/v1.0.0/install.sh | VERSION=cli/v1.0.0 sh
xattr -d com.apple.quarantine /usr/local/bin/fernsicht
fernsicht --version
```

`xattr -d com.apple.quarantine` tells macOS "I trust this file" for
the specific binary. It's the same escape hatch used by tools like
`nvm`, Rustup's `rustup-init`, etc.

**Verify the binary's cosign signature before running it** (belt +
suspenders if you're skipping Gatekeeper):

```bash
cosign verify-blob \
  --certificate fernsicht-darwin-arm64.cert \
  --signature   fernsicht-darwin-arm64.sig \
  --certificate-identity-regexp 'https://github.com/MuteJester/Fernsicht/.+' \
  --certificate-oidc-issuer     https://token.actions.githubusercontent.com \
  /usr/local/bin/fernsicht
```

## "Could not allocate pty" (E022)

Some sandboxed environments (certain containers, restricted
SELinux/AppArmor profiles, `noexec` mount on `/dev/pts`) refuse pty
allocation. Workaround: pass `--no-pty`. The wrapped command runs in
pipe mode — your terminal won't see the colored output the tool
would normally produce, but progress detection still works.

## Magic-prefix lines aren't being detected

```bash
echo "__fernsicht__ progress 50/100"
# ... but no [parse] line in --debug output
```

Common causes:

- **Output buffering** — Python and many other languages
  block-buffer stdout when not interactive. fernsicht sets
  `PYTHONUNBUFFERED=1` by default; check it isn't being clobbered:

  ```bash
  fernsicht run --no-pty -- python -c \
    "import os; print(os.environ.get('PYTHONUNBUFFERED'))"
  # → 1
  ```

  If you've passed `--no-unbuffer`, undo that.

- **Trailing space** — the prefix is `__fernsicht__ ` (with one
  space). `__fernsicht__progress` (no space) doesn't match.

- **Pre-magic content** — the prefix must be at the START of the
  line. `prefix: __fernsicht__ progress 5` won't match.

- **`--no-magic` was passed** — `fernsicht run --debug -- ...` will
  show the resolved flags.

## Tier-1 detection isn't ticking

- **Confidence locking** — auto-detection requires 2 matches in a
  5-second window before locking. A single matching line doesn't
  trigger anything (defensive against false positives).
- **TUI mode** — if your tool emits the alt-screen escape `\e[?1049h`
  (rich, textual, ncurses, vim, htop, etc.), fernsicht disables
  Tier-1 to avoid parsing terminal-redraw garbage. You'll see one
  warn line: "detected fullscreen TUI; auto-detection disabled."
  Use the [magic prefix](magic-prefix.md) instead.
- **`--no-detect` was passed** — disables Tier-1 entirely.

## Progress stays empty

`fernsicht status` shows `running no progress reported`.

- **Wait** - nothing is shown until the command prints a line the
  parser recognises.
- **Check the wrapped command's output** - does it print anything
  matching a Tier-1 pattern or the magic prefix? `fernsicht logs last`
  shows what was recorded.
- **Run with `--debug`** to see the parser's view of stdout:

  ```bash
  fernsicht run --debug --no-pty -- ./your-script.sh 2>&1 | grep '\[parse\]'
  ```

## Performance: progress lags behind the wrapped command

- **Buffering** — see "magic-prefix lines aren't being detected"
  above; same root cause.
- **Event volume** - progress events in `events.jsonl` are thinned to
  a change of at least 1% or one every 30 s, and `job.json` is written
  at most once a second. If your tool emits 1000 progress lines per
  second, `status` still shows the latest value within a second.

## "fernsicht run: unknown command"

You meant `fernsicht run -- <command>` but typed `fernsicht run
<command>` (forgot the `--`). The CLI catches this with a hint:

```
[fernsicht] error: missing `--` separator before the wrapped command.
            Did you mean: fernsicht run -- python train.py
```

## Reporting a bug

If `fernsicht doctor` doesn't help and you've checked the items
above, open an issue at
<https://github.com/MuteJester/Fernsicht/issues> with:

- Output of `fernsicht --version`
- Output of `fernsicht doctor` (redact any proxy credentials —
  the doctor does this for you)
- Output of `fernsicht run --debug -- <your-command> 2>&1 | head -40`
- Your OS + arch (`uname -a`, or System Settings on macOS)
