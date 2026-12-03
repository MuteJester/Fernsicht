"""A fake Snakemake-style pipeline: 20 steps with noisy logs on stdout.

BENCH_DURATION sets the length in seconds (default 240). With
BENCH_FAIL_AT=F it fails in rule align at that fraction, the way
Snakemake reports a missing input.
"""
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from _common import settings, write_end  # noqa: E402

STEPS = 20
NOISE = 30


def main():
    duration, fail_at = settings()
    step_time = duration / STEPS
    print(f"Building DAG of jobs...\nJob stats:\njob      count\nalign    {STEPS}\ntotal    {STEPS}\n", flush=True)
    for i in range(1, STEPS + 1):
        stamp = time.strftime("%a %b %d %H:%M:%S %Y")
        print(f"[{stamp}]\nrule align:\n    input: reads/sample{i:02d}.fq.gz\n    output: aligned/sample{i:02d}.bam\n    jobid: {i}", flush=True)
        for n in range(NOISE):
            print(f"[M::mem_process_seqs] Processed {(n + 1) * 40000} reads in {0.8 + n / 50:.3f} CPU sec", flush=True)
            time.sleep(step_time / NOISE)
        if fail_at is not None and i > round(STEPS * fail_at):
            print(f"Error in rule align:\n    jobid: {i}\n    output: aligned/sample{i:02d}.bam\n"
                  f"MissingInputException in rule align in file Snakefile, line 12:\n"
                  f"Missing input files for rule align:\n    reads/sample{i:02d}.fq.gz", flush=True)
            print("Shutting down, this might take some time.\nExiting because a job execution failed.", file=sys.stderr, flush=True)
            return 1
        print(f"[{stamp}]\nFinished job {i}.\n{i} of {STEPS} steps ({i * 100 // STEPS}%) done", flush=True)
    print("Complete log: .snakemake/log/pipeline.log", flush=True)
    return 0


if __name__ == "__main__":
    code = 1
    try:
        code = main()
    finally:
        write_end(code)
    sys.exit(code)
