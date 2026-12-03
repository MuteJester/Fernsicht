import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import strategies  # noqa: E402

FAST = dict(duration=3, poll_scale=0.05)


def tools(run):
    return [c for c in run.calls if c.kind == "tool"]


def assert_clean(run):
    alive = subprocess.run(["pgrep", "-f", run.workdir], capture_output=True, text=True).stdout.strip()
    assert alive == "", f"processes left from {run.workdir}: {alive}"


def test_poll_tail_sees_pipeline_failure(fernsicht_bin):
    run = strategies.run_one("poll-tail-30", "pipeline-fail", fernsicht=fernsicht_bin, **FAST)
    last = tools(run)[-1].output
    assert "EXITED" in last and "MissingInputException" in last
    assert run.job_code == 1 and run.job_end is not None
    assert_clean(run)


def test_fernsicht_wait_reports_oom(fernsicht_bin):
    run = strategies.run_one("fernsicht-wait", "train-oom", fernsicht=fernsicht_bin, **FAST)
    calls = tools(run)
    assert len(calls) >= 2
    assert "FAILED" in calls[-1].output and "CUDA out of memory" in calls[-1].output
    assert_clean(run)


def test_fernsicht_wait_bg_shape(fernsicht_bin):
    run = strategies.run_one("fernsicht-wait-bg", "train-ok", fernsicht=fernsicht_bin, **FAST)
    kinds = [c.kind for c in run.calls]
    assert kinds == ["tool", "tool", "notify", "tool"], kinds
    assert "succeeded" in run.calls[-1].output
    assert_clean(run)


def test_fernsicht_watch_notifies_per_line(fernsicht_bin):
    run = strategies.run_one("fernsicht-watch", "pipeline-fail", fernsicht=fernsicht_bin, **FAST)
    notes = [c for c in run.calls if c.kind == "notify"]
    assert notes and "MissingInputException" in "".join(c.output for c in notes)
    assert all(c.output.strip() for c in notes)
    assert_clean(run)


def test_foreground_reads_everything(fernsicht_bin):
    run = strategies.run_one("foreground", "train-ok", fernsicht=fernsicht_bin, **FAST)
    assert len(tools(run)) == 1 and "50/50" in tools(run)[0].output
    assert_clean(run)


def test_all_strategies_and_scenarios_known():
    assert set(strategies.STRATEGIES) == {"poll-tail-30", "poll-tail-60", "foreground",
                                          "fernsicht-wait", "fernsicht-wait-bg", "fernsicht-watch"}
    assert set(strategies.SCENARIOS) == {"train-ok", "train-oom", "pipeline-fail"}


def test_run_cli_writes_one_line_per_run(fernsicht_bin, tmp_path):
    out = tmp_path / "runs.jsonl"
    subprocess.run([sys.executable, str(Path(strategies.__file__).with_name("run.py")),
                    "--duration", "2", "--poll-scale", "0.05", "--strategies", "foreground,fernsicht-wait",
                    "--scenarios", "train-ok", "--fernsicht", fernsicht_bin, "--out", str(out)], check=True)
    rows = [__import__("json").loads(l) for l in out.read_text().splitlines()]
    assert sorted(r["strategy"] for r in rows) == ["fernsicht-wait", "foreground"]
    assert all(r["calls"] and r["job_code"] == 0 for r in rows)
