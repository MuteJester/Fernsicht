#!/bin/sh
# Worked example: bash data-processing pipeline using the
# magic-prefix protocol so `fernsicht status` shows live progress per file.
#
# Usage:
#   fernsicht run -- ./pipeline.sh
#
# What you see in your terminal:
#   processing chunk 1/20 ...
#   processing chunk 2/20 ...
#   ...
#
# What `fernsicht status last` shows meanwhile:
#   running · 0% → 100% over the run, task "data pipeline"

set -eu

TOTAL=20

# `start` lifecycle gives the job a task label and resets progress to 0%.
echo '__fernsicht__ start "data pipeline"'

for i in $(seq 1 "$TOTAL"); do
    # Real work would go here (e.g., process a file, hit an API).
    # For demo, just sleep.
    sleep 0.3

    # Tell fernsicht: i out of TOTAL items done. The CLI strips this
    # line from forwarded output so it doesn't clutter your terminal,
    # then records a tick: status, ls and watch show the progress.
    echo "__fernsicht__ progress $i/$TOTAL chunk"

    # Normal user-facing log line — passes through unchanged.
    echo "processing chunk $i/$TOTAL ..."
done

echo '__fernsicht__ end'
echo "pipeline finished"
