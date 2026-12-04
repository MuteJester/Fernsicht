#!/bin/sh
# Build what PyPI gets: the sdist plus one wheel per platform, each
# carrying the fernsicht binary. Used by CI and by python-release.yml.
#
# Needs Go (cli/go.mod) and `python -m build`. Set SOURCE_DATE_EPOCH to
# get binaries identical to the GitHub release for the same commit.
set -eu
cd "$(dirname "$0")"
PY="${PYTHON:-python}"
V="$(grep -E '^version' pyproject.toml | head -1 | cut -d'"' -f2)"

make -C ../../cli cross-compile VERSION="$V"
rm -rf dist
"$PY" -m build --outdir dist
pure="$(ls dist/fernsicht-*-py3-none-any.whl)"
"$PY" build_wheels.py --pure-wheel "$pure" --bin-dir ../../cli/dist --out dist
# The pure wheel is never shipped: pip on a supported platform must
# always pick a wheel that carries the binary.
rm "$pure"
ls -la dist
