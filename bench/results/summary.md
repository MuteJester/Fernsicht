# Scripted-agent benchmark

Real jobs and real commands on real timing; only the agent's decisions are scripted.
Each cell is the median over the repetitions; polling starts at a random point of its interval.
Token figures are estimates: ceil(bytes/4) per output (longer than 30,000 characters: cut in the middle),
40 tokens per tool call, and a context that starts at 20,000 tokens and
is re-read on every turn. Re-read tokens are what a long wait mostly costs; with prompt
caching most of them are cache reads, billed at a fraction of fresh input, so compare
ratios rather than reading them as a bill.

## train-ok

| strategy | tool calls | turns | tokens read | re-read tokens | noticed after (s) | correct |
|---|---:|---:|---:|---:|---:|:---:|
| poll-tail-30 | 10 | 10 | 5,627 | 220,474 | 20.2 | 3/3 |
| poll-tail-60 | 6 | 6 | 3,320 | 127,503 | 31 | 3/3 |
| wait-pid-100 | 4 | 4 | 1,275 | 81,527 | 0.2 | 3/3 |
| bg-native | 2 | 3 | 1,237 | 61,388 | 0 | 3/3 |
| bg-native-tail | 2 | 3 | 1,239 | 61,392 | 0 | 3/3 |
| foreground | 1 | 1 | 1,147 | 21,147 | 0 | 3/3 |
| fernsicht-wait | 4 | 4 | 263 | 80,636 | 0.2 | 3/3 |
| fernsicht-wait-bg | 3 | 4 | 212 | 80,530 | 0.4 | 3/3 |
| fernsicht-digest-bg | 2 | 3 | 178 | 60,341 | 0 | 3/3 |
| fernsicht-watch | 2 | 8 | 172 | 161,066 | 0.2 | 3/3 |

Best fernsicht strategy vs best polling or bounded wait: 0.74× the re-read tokens, 0.14× the tokens read.

Best fernsicht strategy vs best native background + notice: 0.98× the re-read tokens, 0.14× the tokens read.

Best fernsicht strategy vs best foreground (only under 10 min): 2.85× the re-read tokens, 0.16× the tokens read.

## train-oom

| strategy | tool calls | turns | tokens read | re-read tokens | noticed after (s) | correct |
|---|---:|---:|---:|---:|---:|:---:|
| poll-tail-30 | 7 | 7 | 2,255 | 145,775 | 13 | 3/3 |
| poll-tail-60 | 4 | 4 | 1,470 | 82,558 | 24.6 | 3/3 |
| wait-pid-100 | 3 | 3 | 792 | 60,918 | 0.4 | 3/3 |
| bg-native | 2 | 3 | 795 | 60,947 | 0.1 | 3/3 |
| bg-native-tail | 2 | 3 | 799 | 60,952 | 0.1 | 3/3 |
| foreground | 1 | 1 | 708 | 20,708 | 0.1 | 3/3 |
| fernsicht-wait | 3 | 3 | 377 | 60,561 | 0.6 | 3/3 |
| fernsicht-wait-bg | 3 | 4 | 393 | 80,711 | 0.2 | 3/3 |
| fernsicht-digest-bg | 2 | 3 | 356 | 60,519 | 0.1 | 3/3 |
| fernsicht-watch | 2 | 9 | 215 | 181,345 | 0.2 | 3/3 |

Best fernsicht strategy vs best polling or bounded wait: 0.99× the re-read tokens, 0.45× the tokens read.

Best fernsicht strategy vs best native background + notice: 0.99× the re-read tokens, 0.45× the tokens read.

Best fernsicht strategy vs best foreground (only under 10 min): 2.92× the re-read tokens, 0.50× the tokens read.

## pipeline-fail

| strategy | tool calls | turns | tokens read | re-read tokens | noticed after (s) | correct |
|---|---:|---:|---:|---:|---:|:---:|
| poll-tail-30 | 8 | 8 | 4,928 | 180,029 | 19.4 | 3/3 |
| poll-tail-60 | 5 | 5 | 1,246 | 103,226 | 26.6 | 3/3 |
| wait-pid-100 | 3 | 3 | 382 | 60,508 | 0.3 | 3/3 |
| bg-native | 2 | 3 | 7,632 | 67,785 | 0 | 3/3 |
| bg-native-tail | 2 | 3 | 779 | 60,934 | 0 | 3/3 |
| foreground | 1 | 1 | 7,540 | 27,540 | 0 | 3/3 |
| fernsicht-wait | 3 | 3 | 337 | 60,521 | 0.4 | 3/3 |
| fernsicht-wait-bg | 3 | 4 | 351 | 80,669 | 0.4 | 3/3 |
| fernsicht-digest-bg | 2 | 3 | 315 | 60,480 | 0 | 3/3 |
| fernsicht-watch | 2 | 8 | 188 | 161,103 | 0.1 | 3/3 |

Best fernsicht strategy vs best polling or bounded wait: 1.00× the re-read tokens, 0.82× the tokens read.

Best fernsicht strategy vs best native background + notice: 0.99× the re-read tokens, 0.40× the tokens read.

Best fernsicht strategy vs best foreground (only under 10 min): 2.20× the re-read tokens, 0.04× the tokens read.

## Extrapolated to longer jobs

From the measured train-ok outputs: polling repeats once per interval, the bounded
waits once per 100 s; foreground is impossible past 10 minutes. A background
command with a completion notice (native or fernsicht) does not grow with the job, as long
as the agent's tool offers one. Estimates, not runs; watch assumes no stall events.

| strategy | 30 min: turns | 30 min: re-read tokens | 2 h: turns | 2 h: re-read tokens |
|---|---:|---:|---:|---:|
| poll-tail-30 | 61 | 2,207,713 | 241 | 20,389,693 |
| poll-tail-60 | 31 | 865,587 | 121 | 6,229,947 |
| wait-pid-100 | 19 | 389,087 | 73 | 1,574,549 |
| bg-native | 3 | 61,388 | 3 | 61,388 |
| bg-native-tail | 3 | 61,392 | 3 | 61,392 |
| foreground | not possible | – | not possible | – |
| fernsicht-wait | 19 | 392,094 | 73 | 1,632,582 |
| fernsicht-wait-bg | 4 | 80,530 | 4 | 80,530 |
| fernsicht-digest-bg | 3 | 60,341 | 3 | 60,341 |
| fernsicht-watch | 8 | 161,066 | 8 | 161,066 |

