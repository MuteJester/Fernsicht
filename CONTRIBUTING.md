# Contributing to Fernsicht

Thanks for helping make Fernsicht better. This repo is a monorepo
with independently released components (the CLI, the Python SDK and the
R SDK) plus a static website. Each has its own README; this file is a
high-level orchestrator.

## Before you start

- **Bug report or feature request?** Open an
  [issue](https://github.com/MuteJester/Fernsicht/issues/new/choose) —
  the templates prompt for the info we need.
- **Security issue?** Don't open a public issue. Follow
  [`SECURITY.md`](SECURITY.md) instead.
- **Small fix or obvious improvement?** PRs welcome against `main`.
- **Larger change?** Open an issue first so we can align on scope
  before you invest time.

## Repo layout

| Path | Stack | Tests |
|---|---|---|
| [`cli/`](cli/) | Go 1.26+ | `cd cli && make test` |
| [`publishers/python/`](publishers/python/) | Python ≥ 3.10, no dependencies | `cd publishers/python && pytest` |
| [`publishers/r/`](publishers/r/) | R ≥ 4.1, no dependencies | `cd publishers/r && Rscript -e 'testthat::test_local()'` |
| [`site/`](site/) | Static HTML (GitHub Pages) | open `site/index.html` |

Each component's README has detailed dev setup, build targets, and
release notes.

## Running the full test suite locally

```bash
# CLI
(cd cli && make test)

# Python SDK
(cd publishers/python && pip install -e ".[dev]" && pytest)

# R SDK (requires R with testthat, withr and jsonlite)
(cd publishers/r && Rscript -e 'testthat::test_local()')
```

CI runs the Go and Python checks on every pull request (the R SDK is
tested locally for now) —
see [`.github/workflows/ci.yml`](.github/workflows/ci.yml).

## Commit messages

We use [Conventional Commits](https://www.conventionalcommits.org/)
with a component scope:

```
feat(cli): add --json-output flag
fix(python): flush the final progress line on close
docs(readme): clarify install one-liner on Windows
release(python): cut v0.1.3
```

Common types: `feat`, `fix`, `docs`, `test`, `refactor`, `chore`,
`release`. Scope is usually the component directory or a short tag.

## Branches and releases

- `main` is the trunk. CI must pass before merge.
- Releases are driven by tags of the form `<scope>/vX.Y.Z` —
  e.g., `cli/v0.2.0`, `py/v0.2.0`. Each scope has
  its own release workflow in [`.github/workflows/`](.github/workflows/).
- See [`cli/RELEASE.md`](cli/RELEASE.md) for the release playbook.

## Licensing of contributions

Fernsicht is dual-licensed (AGPL-3.0 + commercial — see
[`LICENSE`](LICENSE)). By submitting a contribution you agree it
may be distributed under both. If you're contributing something
substantial and want to discuss this explicitly, raise it in your PR.

## Questions

For "how do I…" questions, open an issue for now. If we enable
GitHub Discussions later, we'll update this doc.
