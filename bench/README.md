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
| `wait-pid-100` | `nohup` the job, then `timeout 100 tail --pid=PID -f /dev/null` and, once it exited, `tail -n 20 job.log`: a bounded blocking wait with plain shell tools |
| `bg-native` | the agent tool's own background command and completion notice (Claude Code has one), then read the whole log |
| `bg-native-tail` | the same, then `tail -n 50 job.log` |
| `foreground` | one call that runs the job and returns all of its output |
| `fernsicht-wait` | `fernsicht run -d`, then `fernsicht wait --timeout 100s` until it stops returning 4 |
| `fernsicht-wait-bg` | `fernsicht run -d`, one background `fernsicht wait`, a completion notice, one read of its output |
| `fernsicht-digest-bg` | `fernsicht run --digest` as the agent tool's background command, the completion notice, then one read of its output: the job's digest |
| `fernsicht-watch` | `fernsicht run -d`, then `fernsicht watch` under a monitor, where every line wakes the agent |

The polling strategies are the behaviours reported in agent issue
trackers (sleep loops, re-reading logs). `wait-pid-100` and the
`bg-native` pair are the best an agent can do without fernsicht, so the
comparison does not credit fernsicht with what the agent's own tools
already offer. Foreground only works while the job fits the agent's
longest allowed command (10 minutes in Claude Code) and blocks the agent
meanwhile.

Every strategy runs 3 times; tables show medians. Polling starts at a
random point of its interval, so its poll clock does not line up with
the job's end.

## Cost model (`report.py`)

- **Tokens read** per output: ceil(UTF-8 bytes / 4), after cutting output longer than 30,000 characters in the middle (the agent shell's limit). Each tool call also costs 40 tokens for the request.
- **Turns**: tool calls plus notifications. Each turn re-reads the whole context, which starts at 20,000 tokens and grows by what was read. **Re-read tokens** is the sum, and it is what a long wait mostly costs.
- **Noticed after**: seconds from the job's end to the first output that reveals it.
- **Correct**: the agent saw the right outcome and, for failures, the error text.
- **Longer jobs** are extrapolated from the measured output sizes: polling repeats per interval, the bounded waits per 100 s, background commands with a notice do not grow, and foreground is impossible past 10 minutes.
- **Caching:** re-read tokens are mostly prompt-cache reads, billed at a fraction of fresh input. Compare ratios; don't read them as a bill.

## What it does not measure

- Real model behaviour: whether an agent picks a good strategy unprompted. That needs live agent sessions.
- Turns lost to the agent's own reasoning, which add to every turn and so favour fewer turns.
- What fernsicht adds beyond waiting: jobs that survive the session, stall detection and the session-start report.

## Run it

```bash
python3 bench/run.py                       # 90 runs (3 reps) in parallel, about 5 minutes; builds the CLI
python3 bench/report.py bench/results/runs.jsonl > bench/results/summary.md
python3 -m pytest bench/tests -q           # harness tests (needs Go to build the CLI)
```

Results are published as they come out, including where fernsicht does
not win.
