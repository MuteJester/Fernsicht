"""Shared bits of the benchmark's fake jobs."""
import json
import os
import time


def settings(default_fail_at=None):
    """Return (duration_seconds, fail_at_fraction_or_None) from the environment."""
    duration = float(os.environ.get("BENCH_DURATION", "240"))
    raw = os.environ.get("BENCH_FAIL_AT", default_fail_at)
    return duration, (float(raw) if raw not in (None, "") else None)


def write_end(code):
    """Record when and how the job ended, for the benchmark's detect_sec."""
    with open(".bench_job_end", "w") as f:
        json.dump({"t": time.time(), "code": code}, f)
