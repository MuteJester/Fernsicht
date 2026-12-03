# Agent benchmark: polling vs fernsicht

What does a long job cost a coding agent while it waits? This benchmark
runs **real jobs and the real commands an agent issues**, on real timing,
and records every byte of output the agent would read. Only the agent's
decisions are scripted. No language model is called, so the token figures
come from a stated model, not a bill.

## Jobs (`jobs/`)

| scenario | job | outcome |
|---|---|---|
| `train-ok` | `train.py`: a tqdm bar over 50 epochs | succeeds |
| `train-oom` | `train.py` with `BENCH_FAIL_AT=0.6` | dies with `CUDA out of memory` |
| `pipeline-fail` | `pipeline.py`: Snakemake-style steps with heavy log noise, `BENCH_FAIL_AT=0.7` | `MissingInputException in rule align` |

Each job takes `BENCH_DURATION` seconds (default 240) and writes when it
ended to `.bench_job_end`.

## Strategies (`strategies.py`)

| strategy | what the scripted agent does |
|---|---|
| `poll-tail-30` | `nohup job > job.log &`, then every 30 s: `sleep 30; tail -n 50 job.log; kill -0 PID \|\| echo EXITED` |
| `poll-tail-60` | the same every 60 s with `tail -n 20` |
| `foreground` | one call that runs the job and returns all of its output |
| `fernsicht-wait` | `fernsicht run -d`, then `fernsicht wait --timeout 100s` until it stops returning 4 |
| `fernsicht-wait-bg` | `fernsicht run -d`, one background `fernsicht wait`, a completion notice, one read of its output |
| `fernsicht-watch` | `fernsicht run -d`, then `fernsicht watch` under a monitor, where every line wakes the agent |

The polling strategies are the behaviours reported in agent issue
trackers (sleep loops, re-reading logs). Foreground only works while the
job fits the agent's longest allowed command (10 minutes in Claude Code)
and blocks the agent meanwhile.

## Cost model (`report.py`)

- **Tokens read** per output: ceil(UTF-8 bytes / 4), after cutting output longer than 30,000 characters in the middle (the agent shell's limit). Each tool call also costs 40 tokens for the request.
- **Turns**: tool calls plus notifications. Each turn re-reads the whole context, which starts at 20,000 tokens and grows by what was read. **Re-read tokens** is the sum, and it is what a long wait mostly costs.
- **Noticed after**: seconds from the job's end to the first output that reveals it.
- **Correct**: the agent saw the right outcome and, for failures, the error text.
- **Longer jobs** are extrapolated from the measured output sizes: polling repeats per interval, the bounded wait per 100 s, the others do not grow, and foreground is impossible past 10 minutes.

## Run it

```bash
python3 bench/run.py                       # 18 runs in parallel, about 5 minutes; builds the CLI
python3 bench/report.py bench/results/runs.jsonl > bench/results/summary.md
python3 -m pytest bench/tests -q           # harness tests (needs Go to build the CLI)
```

Results are published as they come out, including where fernsicht does
not win.
