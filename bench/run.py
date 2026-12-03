"""Run the scripted-agent benchmark: every strategy on every scenario, in parallel.

    python3 bench/run.py [--duration 240] [--strategies a,b] [--scenarios x,y]
                         [--reps 3] [--fernsicht PATH] [--out bench/results/runs.jsonl]

Without --fernsicht the CLI is built from ../cli into a temp dir.
"""
from __future__ import annotations

import argparse
import dataclasses
import json
import os
import subprocess
import sys
import tempfile
import zlib
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import strategies  # noqa: E402


def build_fernsicht() -> str:
    out = Path(tempfile.mkdtemp(prefix="fbench-bin-")) / "fernsicht"
    subprocess.run(["go", "build", "-o", str(out), "./cmd/fernsicht"],
                   cwd=Path(__file__).resolve().parents[1] / "cli", check=True,
                   env=dict(os.environ, GOTOOLCHAIN="auto"))
    return str(out)


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--duration", type=float, default=240)
    ap.add_argument("--poll-scale", type=float, default=1.0, help="scale poll intervals (tests only)")
    ap.add_argument("--strategies", default=",".join(strategies.STRATEGIES))
    ap.add_argument("--scenarios", default=",".join(strategies.SCENARIOS))
    ap.add_argument("--reps", type=int, default=3)
    ap.add_argument("--fernsicht", default="")
    ap.add_argument("--out", default=str(Path(__file__).resolve().parent / "results" / "runs.jsonl"))
    a = ap.parse_args()
    fernsicht = a.fernsicht or build_fernsicht()
    pairs = [(s, sc, r) for sc in a.scenarios.split(",") for s in a.strategies.split(",")
             for r in range(a.reps)]
    for s, sc, _ in pairs:
        if s not in strategies.STRATEGIES or sc not in strategies.SCENARIOS:
            ap.error(f"unknown strategy or scenario: {s} {sc}")
    print(f"running {len(pairs)} runs of ~{a.duration:g}s in parallel", file=sys.stderr)
    with ThreadPoolExecutor(max_workers=len(pairs)) as pool:
        runs = list(pool.map(lambda p: strategies.run_one(p[0], p[1], a.duration, fernsicht, a.poll_scale,
                                                          seed=zlib.crc32(f"{p[0]}|{p[1]}|{p[2]}".encode())), pairs))
    Path(a.out).parent.mkdir(parents=True, exist_ok=True)
    with open(a.out, "w") as f:
        for r in runs:
            f.write(strategies.scrub(json.dumps(dataclasses.asdict(r))) + "\n")
    print(f"wrote {len(runs)} runs to {a.out}", file=sys.stderr)
    return 0


if __name__ == "__main__":
    sys.exit(main())
