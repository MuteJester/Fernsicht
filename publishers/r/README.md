# fernsicht (R)

A local job supervisor for long-running commands, built for AI agents and humans.
This package is its R progress reporter: `blick()` is a drop-in for
`lapply()` that reports progress to the `fernsicht` command-line tool when
your script runs under it.

## Install

```r
remotes::install_github("MuteJester/Fernsicht", subdir = "publishers/r")
```

You also need the `fernsicht` CLI to supervise jobs; see the
[main README](https://github.com/MuteJester/Fernsicht#quick-start).

## Use

```r
library(fernsicht)

fits <- blick(samples, function(s) fit_model(s), label = "Fitting", unit = "sample")

# Or by hand:
start_task("Loading")
for (i in seq_along(files)) {
  load_file(files[[i]])
  tick(i, length(files), unit = "file")
}
end_task()
```

```bash
fernsicht run -d --name fit -- Rscript analysis.R
fernsicht status fit     # 42% (42/100 sample), ETA, stalls, errors
fernsicht wait fit       # exits 0 succeeded, 1 failed, 3 stalled, ...
```

## How it works

`fernsicht run` sets `FERNSICHT_JOB` in the environment of the command it
supervises. When it is set, `blick()` and `tick()` print
`__fernsicht__ {json}` lines to stdout (at most two per second); the
supervisor strips them from the output and records the progress. Child
processes inherit the variable: if your script captures a child's stdout
itself (`system(..., intern = TRUE)`), unset `FERNSICHT_JOB` for that
child so its progress lines don't end up in the captured text. When it
is not set they write nothing to stdout; `blick()` shows a text progress
bar on stderr in interactive sessions. No network, no dependencies.

The line protocol is in
[`cli/docs/magic-prefix.md`](https://github.com/MuteJester/Fernsicht/blob/main/cli/docs/magic-prefix.md).

## License

AGPL-3. See [LICENSE](LICENSE).
