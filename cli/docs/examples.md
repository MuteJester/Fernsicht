# fernsicht recipe book

Worked examples for the most common workflows. Each links to a
runnable example in [`../examples/`](../examples/) when applicable.
Every recipe records a local job; nothing leaves your machine unless a recipe sends an alert.

## Quick reference

| Use case | Recipe |
|---|---|
| Start a long job and check on it later | [Detach, wait and ls](#detach-wait-and-ls) |
| Track a Python script | [Auto-detect tqdm](#auto-detect-tqdm-and-common-counters) |
| Track a snakemake pipeline | [Snakemake](#snakemake) |
| Track a long pytest run | [pytest](#pytest) |
| Track a Docker build | [Docker build](#docker-build) |
| Track a custom shell pipeline | [Bash with magic prefix](#bash-with-magic-prefix) |
| Use it from a CI job | [GitHub Actions / GitLab CI](#cicd) |
| Get pinged when a job ends | [Webhook on completion](#webhook-on-completion) |

## Detach, wait and ls

```bash
fernsicht run -d --name train -- python train.py
# job 1 started · "train"

fernsicht ls                 # every job: state, %, ETA, age
fernsicht status train       # the digest: state, progress, errors, last output
fernsicht watch train        # one line per 10% milestone, until it ends
fernsicht wait train         # block silently; exit code says how it went
echo $?                      # 0 succeeded, 1 failed, 2 canceled/lost, 3 stalled, 4 timed out
fernsicht logs train --errors
fernsicht stop train
```

`wait` is built for scripts and coding agents: one call replaces a
`sleep` loop, and `--until progress:0.5` or `--until match:'epoch 3'`
returns at the moment you care about.

## Auto-detect: tqdm and common counters

Tier-1 detection handles tqdm and tqdm-derivative bars, `[n/N]`,
`N of M`, `Epoch n/N` / `step n/N` and bare percentages out of the
box, no flags needed. (pip's download bars are not detected; use
`--pattern` or the magic prefix for tools whose format isn't listed.)

```bash
fernsicht run -d -- python train.py     # if train.py uses tqdm
```

Then `fernsicht status last` shows the parsed progress:

```
job 1 "python train.py" · running · 41% (410/1000 it) · 3.2 it/s · ETA 3m
```

## Snakemake

Snakemake's "[N of M steps (NN%) done]" line gets matched by
Tier-1's `fraction-of` parser, but for cleaner labels add a
project-local `.fernsicht.toml`:

See [`../examples/snakemake/`](../examples/snakemake/).

```bash
cd examples/snakemake
fernsicht run -- snakemake --cores 4
```

The included `.fernsicht.toml`:

```toml
[run]
default_unit  = "step"

[[detection.patterns]]
name  = "snakemake"
regex = '\[(\d+) of (\d+) steps \((\d+)%\) done\]'
n_capture     = 1
total_capture = 2
```

## pytest

pytest's progress (`xx/yy [25%]`) matches Tier-1's `fraction-of`
parser. For richer integration use the `pytest-tqdm` plugin or a
conftest hook that emits magic prefix per test.

See [`../examples/pytest/`](../examples/pytest/) for a `conftest.py`
that emits per-test magic-prefix progress.

```bash
cd examples/pytest
fernsicht run -- pytest tests/
```

## Docker build

Modern `docker build --progress=plain` emits per-step lines like
`#5 ... [3/8] RUN ...`. Tier-1 catches these:

```bash
fernsicht run -- docker build --progress=plain .
```

For the BuildKit JSON format (`--progress=rawjson`), use a custom
pattern. See [`../examples/docker-build/`](../examples/docker-build/).

## Bash with magic prefix

When your shell pipeline does its own work (no tool with auto-
detectable progress), emit explicit markers:

```bash
fernsicht run -- bash -c '
  files=( /data/*.csv )
  total=${#files[@]}
  for i in "${!files[@]}"; do
      n=$((i + 1))
      echo "__fernsicht__ progress $n/$total file"
      process "${files[$i]}"
  done
'
```

See [`../examples/bash-pipeline/`](../examples/bash-pipeline/) for a
runnable demo.

## CI/CD

### GitHub Actions

Wrap a long step and keep the job record as an artifact:

```yaml
- name: Run integration tests
  run: |
    curl -fsSL https://github.com/MuteJester/Fernsicht/releases/download/cli/v1.0.0/install.sh | VERSION=cli/v1.0.0 sh
    fernsicht run --state-dir "$RUNNER_TEMP/fernsicht" -- pytest tests/integration/
- name: Keep the job record
  if: always()
  uses: actions/upload-artifact@v4
  with:
    name: fernsicht-jobs
    path: ${{ runner.temp }}/fernsicht
```

### GitLab CI

Use `before_script` to install fernsicht once per job:

```yaml
before_script:
  - curl -fsSL https://github.com/MuteJester/Fernsicht/releases/download/cli/v1.0.0/install.sh | VERSION=cli/v1.0.0 sh
script:
  - fernsicht run --strict -- ./long-build.sh
```

`--strict` makes the step fail with exit 255 if the job cannot be
recorded, instead of running unrecorded (your call whether you want
this).

## Webhook on completion

Get a ping when your 6-hour job finishes:

```bash
fernsicht run -d \
    --webhook https://example.com/hooks/fernsicht \
    -- \
    python train.py
```

The webhook is POSTed once when the job ends, with the final job
record (the fields of `job.json`, see
[job-format.md](../../docs/job-format.md), minus `tail` and `errors`:
an alert never carries the command's output):

```json
{
  "event": "job_end",
  "job": {
    "id": 1,
    "name": "",
    "label": "python train.py",
    "state": "succeeded",
    "started_at": "2026-04-19T18:32:00Z",
    "ended_at": "2026-04-20T00:32:00Z",
    "elapsed_sec": 21600,
    "exit": { "code": 0, "signal": null }
  }
}
```

(Shortened here.) Slack incoming-webhooks expect a `text` field, not
arbitrary JSON; pipe through a small adapter (`jq`, a serverless
function, etc.) if you're posting to Slack directly. For a phone or
desktop alert instead, see `fernsicht notify setup`.

## Pinning a label / unit

Long runs benefit from a meaningful label (otherwise `ls` and `status`
show the command, cut to 60 characters):

```bash
fernsicht run --label "Training run #42" --unit batch -- python train.py
```

## Config-file convenience

After you've used the same flags twice, move them into
`.fernsicht.toml`:

```toml
[run]
default_unit  = "step"

[jobs]
stall_after = "30m"   # this pipeline has long quiet stretches

[[detection.patterns]]
name  = "snakemake"
regex = '\[(\d+) of (\d+) steps'
n_capture     = 1
total_capture = 2
```

See [config.md](config.md) for the full schema.

## Want a recipe for a specific tool?

Open an issue at
<https://github.com/MuteJester/Fernsicht/issues> with the tool's
output format and we'll add a recipe (or a Tier-1 parser if it's a
common one).
