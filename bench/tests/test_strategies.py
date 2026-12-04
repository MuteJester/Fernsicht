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
    assert set(strategies.STRATEGIES) == {"poll-tail-30", "poll-tail-60", "wait-pid-100", "bg-native",
                                          "bg-native-tail", "foreground",
                                          "fernsicht-wait", "fernsicht-wait-bg", "fernsicht-watch",
                                          "fernsicht-digest-bg"}
    assert set(strategies.SCENARIOS) == {"train-ok", "train-oom", "pipeline-fail"}


def test_run_cli_writes_one_line_per_run(fernsicht_bin, tmp_path):
    out = tmp_path / "runs.jsonl"
    subprocess.run([sys.executable, str(Path(strategies.__file__).with_name("run.py")),
                    "--duration", "2", "--poll-scale", "0.05", "--strategies", "foreground,fernsicht-wait",
                    "--scenarios", "train-ok", "--reps", "1", "--fernsicht", fernsicht_bin, "--out", str(out)], check=True)
    rows = [__import__("json").loads(l) for l in out.read_text().splitlines()]
    assert sorted(r["strategy"] for r in rows) == ["fernsicht-wait", "foreground"]
    assert all(r["calls"] and r["job_code"] == 0 for r in rows)


def test_native_background_baselines(fernsicht_bin):
    run = strategies.run_one("bg-native", "pipeline-fail", fernsicht=fernsicht_bin, **FAST)
    assert [c.kind for c in run.calls] == ["tool", "notify", "tool"]
    assert "MissingInputException" in run.calls[-1].output
    run = strategies.run_one("bg-native-tail", "train-oom", fernsicht=fernsicht_bin, **FAST)
    assert [c.kind for c in run.calls] == ["tool", "notify", "tool"]
    assert "CUDA out of memory" in run.calls[-1].output
    assert_clean(run)


def test_bounded_wait_without_fernsicht(fernsicht_bin):
    run = strategies.run_one("wait-pid-100", "train-oom", fernsicht=fernsicht_bin, **FAST)
    calls = tools(run)
    assert len(calls) >= 2 and "EXITED" in calls[-1].output and "CUDA out of memory" in calls[-1].output
    assert "fernsicht" not in " ".join(c.cmd for c in run.calls)
    assert_clean(run)


def test_first_poll_is_offset(fernsicht_bin):
    run = strategies.run_one("poll-tail-30", "train-ok", fernsicht=fernsicht_bin, seed=7, **FAST)
    first = float(tools(run)[1].cmd.split()[1].rstrip(";"))
    interval = 30 * FAST["poll_scale"]
    assert 0 < first <= interval and abs(first - interval) > 1e-6


def test_env_isolates_user_config(tmp_path):
    env = strategies.make_env(tmp_path, "/x/fernsicht", 10, None)
    assert env["XDG_CONFIG_HOME"].startswith(str(tmp_path))
    assert env["FERNSICHT_STATE_DIR"].startswith(str(tmp_path))


def test_max_calls_scales_with_duration():
    assert strategies.max_calls(7200, 30) >= 240


def test_scrub_keeps_length():
    s = "out /tmp/fbench-poll-tail-30-train-ok-abc123/train.py and /home/someone/x"
    t = strategies.scrub(s, home="/home/someone")
    assert len(t) == len(s) and "fbench" not in t and "someone" not in t


def test_fernsicht_digest_bg(fernsicht_bin):
    run = strategies.run_one("fernsicht-digest-bg", "pipeline-fail", fernsicht=fernsicht_bin, **FAST)
    assert [c.kind for c in run.calls] == ["tool", "notify", "tool"]
    out = run.calls[-1].output
    assert "MissingInputException" in out and "FAILED (exit 1)" in out
    assert out.count("\n") < 40
    assert_clean(run)
