import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import report  # noqa: E402


def run(calls, job_end=10.0, code=1, scenario="pipeline-fail", strategy="poll-tail-30"):
    return {"strategy": strategy, "scenario": scenario, "workdir": "/tmp/x", "started": 0.0,
            "job_end": job_end, "job_code": code,
            "calls": [{"t": t, "kind": k, "cmd": "c", "output": o} for t, k, o in calls]}


def test_context_and_reread_tokens():
    r = run([(1, "tool", "a" * 400), (5, "tool", "b" * 400), (12, "tool", "EXITED " + "c" * 393)])
    c = report.cost(r)
    assert c["tool_calls"] == 3 and c["turns"] == 3
    assert c["context_tokens"] == 3 * (100 + 40)
    assert c["reread_tokens"] == (20000 + 140) + (20000 + 280) + (20000 + 420)


def test_output_is_capped_like_the_agent_tool():
    r = run([(12, "tool", "EXITED " + "x" * 100_000)])
    assert report.cost(r)["context_bytes"] == report.OUTPUT_CAP


def test_detect_uses_first_revealing_call_after_end():
    r = run([(1, "tool", "50%"), (11, "notify", "progress 90%"), (13, "notify", "job 1 FAILED MissingInputException")],
            strategy="fernsicht-watch")
    assert report.cost(r)["detect_sec"] == 3.0


def test_correct_needs_the_error_text():
    ok = run([(12, "tool", "EXITED\nMissingInputException in rule align")])
    bad = run([(12, "tool", "EXITED\nsome other text")])
    assert report.cost(ok)["correct"] is True
    assert report.cost(bad)["correct"] is False


def test_success_scenario_correct():
    r = run([(12, "tool", "training complete; saved model.pt")], code=0, scenario="train-ok", strategy="foreground")
    c = report.cost(r)
    assert c["correct"] is True and c["detect_sec"] == 2.0


def test_summary_has_ratio_row():
    rows = [run([(12, "tool", "EXITED MissingInputException")], strategy="poll-tail-30"),
            run([(1, "tool", "started"), (12, "tool", "FAILED MissingInputException")], strategy="fernsicht-wait")]
    md = report.summary(rows)
    assert "| poll-tail-30 |" in md and "| fernsicht-wait |" in md and "pipeline-fail" in md


def test_long_output_is_middle_truncated():
    r = run([(12, "tool", "EXITED\n" + "x" * 100_000 + "\nMissingInputException in rule align")],
            strategy="foreground")
    assert report.cost(r)["correct"] is True


def _sized(n):
    return "y" * n


def test_extrapolation():
    poll = run([(1, "tool", "123"), (5, "tool", _sized(400)), (9, "tool", _sized(400)),
                (12, "tool", "EXITED " + _sized(393))], strategy="poll-tail-30", code=0, scenario="train-ok")
    fg = run([(12, "tool", "training complete")], strategy="foreground", code=0, scenario="train-ok")
    bg = run([(1, "tool", "s"), (2, "tool", "bg"), (12, "notify", "completed (exit 0)"), (12, "tool", "succeeded")],
             strategy="fernsicht-wait-bg", code=0, scenario="train-ok")
    two_hours = 120 * 60
    p = report.extrapolate(poll, two_hours)
    assert p["turns"] == 1 + 240  # start + one call per 30 s, the last one reveals the end
    assert report.extrapolate(fg, two_hours) is None  # past the 10-minute foreground limit
    assert report.extrapolate(fg, 300)["turns"] == 1
    assert report.extrapolate(bg, two_hours)["turns"] == 4


def test_wait_timeout_is_not_detection():
    r = run([(1, "tool", "started"), (11, "tool", "job 1 running · 90%\nExit code 4"),
             (14, "tool", "job 1 FAILED MissingInputException\nExit code 1")], strategy="fernsicht-wait")
    assert report.cost(r)["detect_sec"] == 4.0


def test_polling_detects_at_its_own_stop_condition():
    r = run([(1, "tool", "123"), (11, "tool", "MissingInputException in rule align"),
             (14, "tool", "MissingInputException in rule align\nEXITED")], strategy="poll-tail-30")
    assert report.cost(r)["detect_sec"] == 4.0


def test_summary_takes_median_over_reps():
    rows = []
    for n in (1, 3, 5):  # 1, 3 and 5 polls after the start call
        calls = [(0, "tool", "1")] + [(i + 1, "tool", "x") for i in range(n - 1)] + [(12, "tool", "EXITED MissingInputException")]
        rows.append(run(calls, strategy="poll-tail-30"))
    md = report.summary(rows)
    assert "| poll-tail-30 | 4 |" in md  # median of 2, 4 and 6 tool calls


def test_error_read_just_before_the_outcome_line_counts():
    r = run([(1, "tool", "started"), (12, "notify", "error L10: RuntimeError: MissingInputException in rule align"),
             (12, "notify", "job 1  FAILED (exit 1)")], strategy="fernsicht-watch")
    assert report.cost(r)["correct"] is True
