# Fernsicht (Python)

<!-- mcp-name: io.github.MuteJester/fernsicht -->

A local job supervisor for long-running commands, built for AI agents and humans.
This package is its Python progress bar: `blick` reports your loop's
progress to the `fernsicht` command-line tool when your script runs under
it, and is a plain terminal progress bar everywhere else.

## Install

```bash
pip install fernsicht
```

This also installs the `fernsicht` command-line tool, which supervises
the jobs: the package carries its binary for Linux, macOS and Windows on
x86-64 and ARM64 (`uv tool install fernsicht` and `pipx install fernsicht`
work too). On another platform pip falls back to the pure-Python
package; install the CLI as the
[main README](https://github.com/MuteJester/Fernsicht#1-install) shows.

## Use

```python
from fernsicht import blick, manual

for item in blick(items, desc="Training", unit="batch"):
    process(item)

with manual(total=100, desc="Uploading") as bar:
    for chunk in stream:
        upload(chunk)
        bar.update(len(chunk))
```

Both forms end the bar when the loop raises, so the supervisor records
where the job stopped. A `manual()` bar outside a `with` block needs its
own `bar.close()`, ideally in a `finally:`.

Then run the script as a job:

```bash
fernsicht run -d --name train -- python train.py
fernsicht status train      # 42% (420/1000 batch), ETA, stalls, errors
fernsicht wait train        # exits 0 succeeded, 1 failed, 3 stalled, ...
```

## How it works

`fernsicht run` sets `FERNSICHT_JOB` in the environment of the command it
supervises. When that variable is set, `blick` prints
`__fernsicht__ {json}` lines to stdout (at most two per second); the
supervisor strips them from the output and records the progress. Child
processes inherit the variable: if your script captures a child's stdout
itself (`subprocess.check_output`), unset `FERNSICHT_JOB` in that child's
environment so its progress lines don't end up in the captured text.
When it is not set, `blick` never writes to stdout and draws a one-line bar on
stderr if stderr is a terminal. There is no network traffic and there
are no runtime dependencies.

The line protocol is documented in
[`cli/docs/magic-prefix.md`](https://github.com/MuteJester/Fernsicht/blob/main/cli/docs/magic-prefix.md);
any language can print the same lines without an SDK.

## API

- `blick(iterable=None, desc=None, total=None, unit="it", disable=False, file=None)`:
  wrap an iterable. `total` defaults to `len(iterable)` when available.
- `manual(total=None, desc=None, unit="it", disable=False, file=None)`:
  a bar you advance with `update(n=1)`.
- Both return a `FernsichtBar` with `update()`, `set_description()`,
  `close()`, `n`, `total`, and context-manager support.

## License

Apache-2.0. See [LICENSE](LICENSE).
