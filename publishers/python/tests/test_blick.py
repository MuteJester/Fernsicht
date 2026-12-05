"""Tests for the thin-emitter blick (1.0).

Under fernsicht (FERNSICHT_JOB set) blick prints __fernsicht__ lines to
stdout for the supervisor to strip and parse; otherwise it never writes
to stdout.
"""

from __future__ import annotations

import io
import json

import pytest

import fernsicht
from fernsicht import _blick, blick, manual

PREFIX = "__fernsicht__ "


def magic(out: str) -> list[dict]:
    lines = [ln for ln in out.splitlines() if ln]
    assert all(ln.startswith(PREFIX) for ln in lines), lines
    return [json.loads(ln[len(PREFIX):]) for ln in lines]


@pytest.fixture
def supervised(monkeypatch):
    monkeypatch.setenv("FERNSICHT_JOB", "j1")


@pytest.fixture
def unsupervised(monkeypatch):
    monkeypatch.delenv("FERNSICHT_JOB", raising=False)


def test_public_api():
    assert fernsicht.__all__ == ["FernsichtBar", "blick", "manual"]



def test_version_is_the_release_and_matches_pyproject():
    import re
    from pathlib import Path

    pyproject = (Path(__file__).resolve().parents[1] / "pyproject.toml").read_text()
    version = re.search(r'^version = "([^"]+)"', pyproject, re.M).group(1)
    assert fernsicht.__version__ == version
    assert version == "1.0.0"


def test_supervised_emits_start_progress_end(supervised, capsys):
    assert list(blick(range(3), desc="Train")) == [0, 1, 2]
    events = magic(capsys.readouterr().out)
    assert events[0] == {"event": "start", "label": "Train"}
    assert events[-1] == {"event": "end"}
    assert events[-2] == {"n": 3, "total": 3, "unit": "it"}


def test_default_label(supervised, capsys):
    list(blick(range(1)))
    assert magic(capsys.readouterr().out)[0] == {"event": "start", "label": "fernsicht"}


def test_unsupervised_writes_nothing_to_stdout(unsupervised, capsys):
    for _ in blick(range(1000), desc="x"):
        pass
    assert capsys.readouterr().out == ""


def test_empty_job_env_is_unsupervised(monkeypatch, capsys):
    monkeypatch.setenv("FERNSICHT_JOB", "")
    list(blick(range(3)))
    assert capsys.readouterr().out == ""


def test_unknown_total_omits_total(supervised, capsys):
    list(blick((i for i in range(5)), desc="gen"))
    events = magic(capsys.readouterr().out)
    progress = [e for e in events if "event" not in e]
    assert progress and all("total" not in e for e in progress)
    assert progress[-1]["n"] == 5


def test_exception_still_emits_end(supervised, capsys):
    with pytest.raises(ValueError):
        for i in blick(range(5)):
            if i == 2:
                raise ValueError("boom")
    events = magic(capsys.readouterr().out)
    assert events[-1] == {"event": "end"}
    assert sum(1 for e in events if e.get("event") == "end") == 1


def test_label_escaping(supervised, capsys):
    label = 'a "b"\nc\\'
    list(blick(range(1), desc=label))
    out = capsys.readouterr().out
    assert magic(out)[0]["label"] == label
    assert len(out.splitlines()) == len(magic(out))


def test_throttle_bounds_lines(supervised, capsys):
    list(blick(range(1_000_000)))
    events = magic(capsys.readouterr().out)
    progress = [e for e in events if "event" not in e]
    assert len(progress) < 50
    assert progress[-1]["n"] == 1_000_000


def test_throttle_interval_is_patchable(supervised, capsys, monkeypatch):
    monkeypatch.setattr(_blick, "_EMIT_INTERVAL", 0.0)
    list(blick(range(4)))
    progress = [e for e in magic(capsys.readouterr().out) if "event" not in e]
    assert [e["n"] for e in progress] == [1, 2, 3, 4]


def test_n_clamped_to_total(supervised, capsys):
    with manual(total=3) as b:
        b.update(5)
    progress = [e for e in magic(capsys.readouterr().out) if "event" not in e]
    assert progress[-1] == {"n": 3, "total": 3, "unit": "it"}


def test_manual_update_and_context_manager(supervised, capsys):
    with manual(total=10, desc="m") as b:
        b.update(4)
        b.update(6)
        assert b.n == 10 and b.total == 10
    events = magic(capsys.readouterr().out)
    assert events[0] == {"event": "start", "label": "m"}
    assert [e for e in events if "event" not in e][-1]["n"] == 10
    assert sum(1 for e in events if e.get("event") == "end") == 1


def test_close_is_idempotent(supervised, capsys):
    b = manual(total=1)
    b.update()
    b.close()
    b.close()
    assert sum(1 for e in magic(capsys.readouterr().out) if e.get("event") == "end") == 1


def test_set_description_relabels(supervised, capsys, monkeypatch):
    monkeypatch.setattr(_blick, "_EMIT_INTERVAL", 0.0)
    with manual(total=2, desc="a") as b:
        b.update()
        b.set_description("b")
        b.update()
    assert {"event": "label", "label": "b"} in magic(capsys.readouterr().out)


def test_len(unsupervised):
    assert len(blick(range(7))) == 7


def test_legacy_kwargs_rejected():
    with pytest.raises(TypeError):
        blick(range(1), server_url="x", disable=True)
    with pytest.raises(TypeError):
        manual(total=1, max_viewers=3, disable=True)


def test_unknown_kwarg_is_type_error():
    with pytest.raises(TypeError):
        blick(range(1), bogus=1)


def test_disable_is_silent(supervised, capsys):
    list(blick(range(10), disable=True))
    out = capsys.readouterr()
    assert out.out == "" and out.err == ""


class _TTY(io.StringIO):
    def isatty(self) -> bool:
        return True


def test_unsupervised_bar_on_tty(unsupervised, capsys):
    f = _TTY()
    list(blick(range(4), desc="Load", file=f))
    text = f.getvalue()
    assert "Load: 100% 4/4" in text and text.endswith("\n")
    assert capsys.readouterr().out == ""


def test_unsupervised_bar_unknown_total(unsupervised):
    f = _TTY()
    list(blick((i for i in range(3)), desc="g", file=f, unit="row"))
    assert "g: 3 row" in f.getvalue()


def test_unsupervised_non_tty_is_silent(unsupervised):
    f = io.StringIO()
    list(blick(range(3), file=f))
    assert f.getvalue() == ""


class _IntLike:
    """Stands in for numpy.int64: int()-convertible, not JSON-serializable."""

    def __init__(self, v: int) -> None:
        self.v = v

    def __int__(self) -> int:
        return self.v

    def __index__(self) -> int:
        return self.v

    def __radd__(self, other: int) -> int:
        return other + self.v


def test_non_int_counts_are_coerced(supervised, capsys):
    with manual(total=_IntLike(10)) as b:  # type: ignore[arg-type]
        b.update(_IntLike(3))  # type: ignore[arg-type]
        b.update(2.0)  # type: ignore[arg-type]
    progress = [e for e in magic(capsys.readouterr().out) if "event" not in e]
    assert progress[-1] == {"n": 5, "total": 10, "unit": "it"}
    assert all(isinstance(e["n"], int) for e in progress)


def test_emit_never_raises_into_the_loop(supervised, monkeypatch):
    class Broken:
        def write(self, s):
            raise OSError("broken pipe")

        def flush(self):
            raise OSError("broken pipe")

    monkeypatch.setattr("sys.stdout", Broken())
    assert list(blick(range(3), desc="x")) == [0, 1, 2]
    monkeypatch.setattr("sys.stdout", None)
    assert list(blick(range(2))) == [0, 1]


@pytest.mark.parametrize("desc", ["", "   "])
def test_empty_description_uses_default_label(supervised, capsys, desc):
    bar = manual(total=3)
    bar.update(1)
    bar.set_description(desc)
    bar.close()
    labels = [e["label"] for e in magic(capsys.readouterr().out) if e.get("event") == "label"]
    assert labels == ["fernsicht"]


def test_empty_iterable_emits_nothing(supervised, capsys):
    assert list(blick([])) == []
    assert capsys.readouterr().out == ""


def test_crash_on_first_item_still_reports(supervised, capsys):
    with pytest.raises(RuntimeError):
        for _ in blick(range(5), desc="Train"):
            raise RuntimeError("oom")
    events = magic(capsys.readouterr().out)
    assert events[0] == {"event": "start", "label": "Train"}
    assert {"n": 0, "total": 5, "unit": "it"} in events
    assert events[-1] == {"event": "end"}


def test_manual_exception_before_update_reports(supervised, capsys):
    with pytest.raises(RuntimeError):
        with manual(desc="Upload"):
            raise RuntimeError("boom")
    events = magic(capsys.readouterr().out)
    assert events[0] == {"event": "start", "label": "Upload"}
    assert events[-1] == {"event": "end"}


def test_manual_with_total_closed_without_updates_reports(supervised, capsys):
    manual(total=100, desc="Upload").close()
    events = magic(capsys.readouterr().out)
    assert events[0] == {"event": "start", "label": "Upload"}
    assert {"n": 0, "total": 100, "unit": "it"} in events


def test_non_string_desc_never_raises(supervised, capsys, tmp_path):
    assert list(blick(range(2), desc=tmp_path)) == [0, 1]
    events = magic(capsys.readouterr().out)
    assert events[0] == {"event": "start", "label": str(tmp_path)}
