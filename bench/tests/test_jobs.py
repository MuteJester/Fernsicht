import json
import os
import subprocess
import sys
import time
from pathlib import Path

JOBS = Path(__file__).resolve().parent.parent / "jobs"


def run_job(tmp_path, name, **env):
    e = {k: v for k, v in os.environ.items() if not k.startswith("BENCH_")}
    e.update({k: str(v) for k, v in env.items()})
    t0 = time.monotonic()
    p = subprocess.run([sys.executable, str(JOBS / name)], cwd=tmp_path, env=e,
                       capture_output=True, text=True, timeout=60)
    return p, time.monotonic() - t0


def sidecar(tmp_path):
    return json.loads((tmp_path / ".bench_job_end").read_text())


def test_train_succeeds(tmp_path):
    p, _ = run_job(tmp_path, "train.py", BENCH_DURATION=1)
    assert p.returncode == 0, p.stderr
    assert sidecar(tmp_path)["code"] == 0
    assert "50/50" in p.stderr


def test_train_fails_with_cuda_oom(tmp_path):
    p, _ = run_job(tmp_path, "train.py", BENCH_DURATION=1, BENCH_FAIL_AT=0.5)
    assert p.returncode == 1
    assert "CUDA out of memory" in p.stderr
    assert sidecar(tmp_path)["code"] == 1


def test_pipeline_fails_at_70(tmp_path):
    p, _ = run_job(tmp_path, "pipeline.py", BENCH_DURATION=1, BENCH_FAIL_AT=0.7)
    assert p.returncode == 1
    assert "14 of 20 steps (70%) done" in p.stdout
    assert "MissingInputException in rule align" in p.stdout + p.stderr
    assert "15 of 20" not in p.stdout
    assert sidecar(tmp_path)["code"] == 1


def test_pipeline_is_noisy(tmp_path):
    p, _ = run_job(tmp_path, "pipeline.py", BENCH_DURATION=1)
    assert p.returncode == 0
    assert p.stdout.count("\n") > 400


def test_duration_respected(tmp_path):
    _, took = run_job(tmp_path, "pipeline.py", BENCH_DURATION=2)
    assert 1.8 <= took <= 3.5
