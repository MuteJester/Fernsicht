# Scripted-agent benchmark

Real jobs and real commands on real timing; only the agent's decisions are scripted.
Token figures are estimates: ceil(bytes/4) per output (longer than 30,000 characters: cut in the middle),
40 tokens per tool call, and a context that starts at 20,000 tokens and
is re-read on every turn. Re-read tokens are what a long wait mostly costs.

## train-ok

| strategy | tool calls | turns | tokens read | re-read tokens | noticed after (s) | correct |
|---|---:|---:|---:|---:|---:|:---:|
| poll-tail-30 | 10 | 10 | 5,947 | 222,160 | 29.9 | yes |
| poll-tail-60 | 6 | 6 | 3,818 | 129,286 | 59.9 | yes |
| foreground | 1 | 1 | 1,147 | 21,147 | 0 | yes |
| fernsicht-wait | 4 | 4 | 270 | 80,667 | 0.5 | yes |
| fernsicht-wait-bg | 3 | 4 | 202 | 80,520 | 0.2 | yes |
| fernsicht-watch | 2 | 14 | 232 | 282,320 | 0.2 | yes |

Best fernsicht strategy vs best polling: 0.62× the re-read tokens, 0.05× the tokens read.

Best fernsicht strategy vs best foreground (only under 10 min): 3.81× the re-read tokens, 0.18× the tokens read.

## train-oom

| strategy | tool calls | turns | tokens read | re-read tokens | noticed after (s) | correct |
|---|---:|---:|---:|---:|---:|:---:|
| poll-tail-30 | 6 | 6 | 2,030 | 124,884 | 5.9 | yes |
| poll-tail-60 | 4 | 4 | 1,517 | 82,703 | 35.9 | yes |
| foreground | 1 | 1 | 690 | 20,690 | 0 | yes |
| fernsicht-wait | 3 | 3 | 437 | 60,629 | 0.4 | yes |
| fernsicht-wait-bg | 3 | 4 | 442 | 80,760 | 0.6 | yes |
| fernsicht-watch | 2 | 12 | 245 | 241,957 | 0 | yes |

Best fernsicht strategy vs best polling: 0.73× the re-read tokens, 0.29× the tokens read.

Best fernsicht strategy vs best foreground (only under 10 min): 2.93× the re-read tokens, 0.63× the tokens read.

## pipeline-fail

| strategy | tool calls | turns | tokens read | re-read tokens | noticed after (s) | correct |
|---|---:|---:|---:|---:|---:|:---:|
| poll-tail-30 | 8 | 8 | 5,167 | 180,990 | 30 | yes |
| poll-tail-60 | 5 | 5 | 1,396 | 103,676 | 59.9 | yes |
| foreground | 1 | 1 | 7,540 | 27,540 | 0 | yes |
| fernsicht-wait | 3 | 3 | 329 | 60,518 | 0 | yes |
| fernsicht-wait-bg | 3 | 4 | 337 | 80,655 | 0.1 | yes |
| fernsicht-watch | 2 | 6 | 168 | 120,765 | 0.1 | yes |

Best fernsicht strategy vs best polling: 0.58× the re-read tokens, 0.24× the tokens read.

Best fernsicht strategy vs best foreground (only under 10 min): 2.20× the re-read tokens, 0.04× the tokens read.

## Extrapolated to longer jobs

From the measured train-ok outputs: polling repeats once per interval, the bounded
wait once per 100 s; foreground is impossible past 10 minutes. Estimates, not runs.

| strategy | 30 min: turns | 30 min: re-read tokens | 2 h: turns | 2 h: re-read tokens |
|---|---:|---:|---:|---:|
| poll-tail-30 | 61 | 2,310,137 | 241 | 22,009,157 |
| poll-tail-60 | 31 | 923,123 | 121 | 7,130,063 |
| foreground | not possible | – | not possible | – |
| fernsicht-wait | 19 | 393,445 | 73 | 1,653,589 |
| fernsicht-wait-bg | 4 | 80,520 | 4 | 80,520 |
| fernsicht-watch | 14 | 282,320 | 14 | 282,320 |

