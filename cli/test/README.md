# Testing fernsicht

One command runs everything and writes a report:

```
cd cli
make check                 # or: go run ./test/check
make check FUZZ=30s        # also explore each fuzzer for 30 seconds
```

It takes about two minutes. The report shows each stage, every suite,
failures with their output, the slowest tests, the feature catalog,
coverage of unit and end-to-end tests together (the binary the
end-to-end tests run is built with coverage on), and what to check by
hand before a release. The exit code is 0 only when every stage
passed, and the report lands in `test/reports/latest.md` (plus a dated
copy; the folder is git-ignored). Run one stage with
`go run ./test/check -only e2e` (stages: `format`, `vet`, `unit`, `e2e`,
`scenarios`, `catalog`, `python`, `fuzz`).

## Layout

| Folder | What it tests | How |
|---|---|---|
| `internal/*/…_test.go`, `cmd/fernsicht/…_test.go` | each package's logic: parsers, stall rules, the job store, cards, alerts, MCP | unit tests, run with `-race`; `Fuzz…` functions for input parsers |
| `test/e2e/<area>/` | each feature through the built binary, one suite per area | black-box: build once, run commands, read job files |
| `test/scenarios/` | whole journeys across features: agent handoff, a stuck job, many jobs at once, an MCP session, store upkeep | black-box, several commands per test |
| `test/catalog/` | that every feature has a test | reads the surface from the program, see below |
| `test/install/` | `install.sh`, `install.ps1`, brew and scoop templates | pytest against a local fake release |
| `../publishers/python/tests/` | the Python progress helper and the wheels | pytest |
| `test/harness/` | shared ground for `e2e` and `scenarios` | not tests: helpers |
| `test/check/` | the runner above | not tests |

The end-to-end areas:

| Suite | Covers |
|---|---|
| `run` | foreground and detached `run`, exit codes, environment, progress parsing, config patterns, `--digest`, options |
| `jobs` | `ls`, `status`, `logs`, `wait`, `watch`, help, job lifetime and lost supervisors |
| `stall` | stuck-or-slow detection with real CPU load |
| `cards` | job cards, notes, `follow`/`unfollow`, `[cards]` limits |
| `alerts` | `notify setup/test/status`, ntfy, webhook, alert commands, Codex wake |
| `mcp` | the MCP server and its tools |
| `agents` | `agents snippet/install`, the Claude Code plugin files |
| `commands` | `doctor`, `demo`, `completion`, help and typo suggestions |
| `docs` | the docs match the program |

## The feature catalog

`test/catalog` makes "is every feature tested?" a check rather than a
hope. It reads the user-facing surface from the program itself:
commands, subcommands and flags (from `fernsicht completion fish`,
cross-checked against each `--help`), config keys (the config struct),
MCP tools and arguments (`tools/list`) and `FERNSICHT_*` variables (the
code and the docs). It fails when an item has no test that uses it.

- A new flag, key, tool or variable without a test fails the check.
  Write the test, or, rarely, list the item in `test/catalog/untested.txt`
  with a reason.
- `test/catalog/behaviors.md` maps what the docs promise beyond the
  surface (stall rules, lost detection, pruning, follower delivery, …)
  to the tests that pin it. Every named test must exist. Lines marked
  `UNTESTED (reason)` need a person; the report lists them under
  "Check by hand before a release".

## Writing a test

- A feature through the binary: add it to the suite of its area in
  `test/e2e/<area>/`, using the harness (`JobsDir`, `RunIn`, `WaitJob`,
  `ReadCard`, `NewNtfy`, `FakeCodex`, `NewMCPClient`, …). Each test gets
  its own state directory; the harness never touches your real state,
  config, ntfy topic or agent session.
- A journey across features: `test/scenarios/`.
- A new promise in the docs: add a line to `test/catalog/behaviors.md`.
- Tests that need unix tools skip on Windows unless their name contains
  `Windows`; CI runs Linux, macOS and Windows.
