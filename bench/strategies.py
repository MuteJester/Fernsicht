"""Scripted agents for the benchmark.

Each strategy runs the real job and the real commands an agent would issue,
on real timing, and records every tool call with the exact output the agent
would read. Only the decision policy is scripted.
"""
from __future__ import annotations

import json
import math
import os
import random
import re
import shutil
import subprocess
import tempfile
import time
from dataclasses import dataclass, field
from pathlib import Path
from typing import Callable

JOBS = Path(__file__).resolve().parent / "jobs"

# scenario -> (script, BENCH_FAIL_AT or None)
SCENARIOS = {
    "train-ok": ("train.py", None),
    "train-oom": ("train.py", "0.6"),
    "pipeline-fail": ("pipeline.py", "0.7"),
}

def max_calls(duration: float, interval: float) -> int:
    """Upper bound on a waiting loop's calls: guards a strategy against a bug."""
    return max(30, math.ceil(duration / interval) + 10)


def scrub(text: str, home: str = os.path.expanduser("~")) -> str:
    """Hide temp and home paths, keeping every string's length (so costs do not change)."""
    def mask(m: re.Match) -> str:
        return ("<tmp" + "_" * len(m.group(0)))[: len(m.group(0)) - 1] + ">"
    text = re.sub(r"/tmp/fbench-[A-Za-z0-9_.-]+", mask, text)
    if home and home != "/":
        text = text.replace(home, ("<home" + "_" * len(home))[: len(home) - 1] + ">")
    return text


@dataclass
class Call:
    t: float
    kind: str  # "tool" or "notify"
    cmd: str
    output: str


@dataclass
class Run:
    strategy: str
    scenario: str
    workdir: str
    started: float
    calls: list[Call] = field(default_factory=list)
    job_end: float | None = None
    job_code: int | None = None


@dataclass
class Ctx:
    workdir: Path
    job: str  # shell command that runs the job
    env: dict
    fernsicht: str
    poll_scale: float
    duration: float
    rng: random.Random
    calls: list[Call] = field(default_factory=list)

    def tool(self, cmd: str) -> tuple[str, int]:
        """Run cmd as one agent tool call; record and return its output."""
        p = subprocess.run(["bash", "-c", cmd], cwd=self.workdir, env=self.env,
                           stdout=subprocess.PIPE, stderr=subprocess.STDOUT, start_new_session=True)
        out = p.stdout.decode("utf-8", "replace")
        if p.returncode != 0:
            out += f"\nExit code {p.returncode}"
        self.calls.append(Call(time.time(), "tool", cmd, out))
        return out, p.returncode

    def note(self, cmd: str, out: str, kind: str = "tool") -> None:
        self.calls.append(Call(time.time(), kind, cmd, out))

    def secs(self, s: float) -> float:
        return max(0.2, s * self.poll_scale)


def _nohup(c: Ctx) -> str:
    out, _ = c.tool(f"nohup {c.job} > job.log 2>&1 & echo $!")
    return out.strip().splitlines()[-1]


def _poll_tail(every: float, lines: int) -> Callable[[Ctx], None]:
    def strategy(c: Ctx) -> None:
        pid = _nohup(c)
        # The agent's poll clock has no relation to when the job ends: the
        # first poll comes after a random part of the interval.
        wait = every * (1 - c.rng.random())
        for _ in range(max_calls(c.duration, every)):
            out, _ = c.tool(f"sleep {c.secs(wait):.3f}; tail -n {lines} job.log; "
                            f"kill -0 {pid} 2>/dev/null || echo EXITED")
            if "EXITED" in out:
                return
            wait = every
    return strategy


def _wait_pid(c: Ctx) -> None:
    """A bounded blocking wait without fernsicht: plain shell tools only."""
    pid = _nohup(c)
    for _ in range(max_calls(c.duration, 100)):
        out, _ = c.tool(f"timeout {c.secs(100):.3f} tail --pid={pid} -f /dev/null; "
                        f"if kill -0 {pid} 2>/dev/null; then echo RUNNING; "
                        f"else echo EXITED; tail -n 20 job.log; fi")
        if "EXITED" in out:
            return


def _bg_native(read: str, wrap: str = "{job} > job.log 2>&1") -> Callable[[Ctx], None]:
    """The agent's own background command and completion notice, then one read."""
    def strategy(c: Ctx) -> None:
        cmd = wrap.format(job=c.job)
        c.note(cmd, "Command running in background with ID: bg1. You will be notified when it completes.")
        p = subprocess.run(["bash", "-c", cmd], cwd=c.workdir, env=c.env, start_new_session=True)
        c.note("(notification)", f'Background command "{cmd}" completed (exit code {p.returncode})', "notify")
        c.tool(read)
    return strategy


def _foreground(c: Ctx) -> None:
    c.tool(f"{c.job} 2>&1")


def _start(c: Ctx) -> None:
    c.tool(f"fernsicht run -d --name job -- {c.job}")


def _fernsicht_wait(c: Ctx) -> None:
    _start(c)
    timeout = f"{c.secs(100):.3f}s"
    for _ in range(max_calls(c.duration, 100)):
        _, code = c.tool(f"fernsicht wait job --timeout {timeout}")
        if code != 4:
            return


def _fernsicht_wait_bg(c: Ctx) -> None:
    _start(c)
    cmd = "fernsicht wait job"
    c.note(cmd, "Command running in background with ID: bg1. You will be notified when it completes.")
    p = subprocess.run(["bash", "-c", cmd], cwd=c.workdir, env=c.env,
                       stdout=subprocess.PIPE, stderr=subprocess.STDOUT, start_new_session=True)
    c.note("(notification)", f'Background command "{cmd}" completed (exit code {p.returncode})', "notify")
    out = p.stdout.decode("utf-8", "replace")
    if p.returncode != 0:
        out += f"\nExit code {p.returncode}"
    c.note("read background output", out)


def _fernsicht_watch(c: Ctx) -> None:
    _start(c)
    cmd = "fernsicht watch job"
    c.note(f"Monitor: {cmd}", "Monitor started; each output line will arrive as a notification.")
    p = subprocess.Popen(["bash", "-c", cmd], cwd=c.workdir, env=c.env, stdout=subprocess.PIPE,
                         stderr=subprocess.STDOUT, text=True, errors="replace", start_new_session=True)
    for line in p.stdout:
        if line.strip():
            c.note("(monitor event)", line, "notify")
    p.wait()


STRATEGIES: dict[str, Callable[[Ctx], None]] = {
    "poll-tail-30": _poll_tail(30, 50),
    "poll-tail-60": _poll_tail(60, 20),
    "wait-pid-100": _wait_pid,
    "bg-native": _bg_native("cat job.log"),
    "bg-native-tail": _bg_native("tail -n 50 job.log"),
    "foreground": _foreground,
    "fernsicht-wait": _fernsicht_wait,
    "fernsicht-wait-bg": _fernsicht_wait_bg,
    # The background command's output file holds only the digest.
    "fernsicht-digest-bg": _bg_native("cat job.out", "fernsicht run --digest --name job -- {job} > job.out 2>&1"),
    "fernsicht-watch": _fernsicht_watch,
}


def _cleanup(workdir: str) -> None:
    """Kill anything still running from this run's workdir."""
    for sig in ("TERM", "KILL"):
        subprocess.run(["pkill", f"-{sig}", "-f", workdir], capture_output=True)
        deadline = time.time() + 3
        while time.time() < deadline:
            if subprocess.run(["pgrep", "-f", workdir], capture_output=True).returncode != 0:
                return
            time.sleep(0.1)


def make_env(workdir: Path, fernsicht: str, duration: float, fail_at: str | None) -> dict:
    """The run's environment: no BENCH_/FERNSICHT_ settings or user config leak in."""
    env = {k: v for k, v in os.environ.items() if not k.startswith(("BENCH_", "FERNSICHT_"))}
    env.update(BENCH_DURATION=str(duration), FERNSICHT_STATE_DIR=str(workdir / "state"),
               XDG_CONFIG_HOME=str(workdir / "config"),
               PATH=os.path.dirname(os.path.abspath(fernsicht)) + os.pathsep + env.get("PATH", ""))
    if fail_at:
        env["BENCH_FAIL_AT"] = fail_at
    return env


def run_one(strategy: str, scenario: str, duration: float = 240, fernsicht: str = "fernsicht",
            poll_scale: float = 1.0, keep: bool = False, seed: int | None = None) -> Run:
    """Run one strategy on one scenario in a fresh temp dir and return its call log."""
    script, fail_at = SCENARIOS[scenario]
    workdir = Path(tempfile.mkdtemp(prefix=f"fbench-{strategy}-{scenario}-"))
    for f in ("_common.py", "train.py", "pipeline.py"):
        shutil.copy(JOBS / f, workdir / f)
    env = make_env(workdir, fernsicht, duration, fail_at)
    ctx = Ctx(workdir, f"python3 {workdir / script}", env, fernsicht, poll_scale, duration,
              random.Random(seed))
    run = Run(strategy, scenario, str(workdir), time.time())
    try:
        STRATEGIES[strategy](ctx)
    finally:
        _cleanup(str(workdir))
    run.calls = ctx.calls
    end = workdir / ".bench_job_end"
    if end.exists():
        rec = json.loads(end.read_text())
        run.job_end, run.job_code = rec["t"], rec["code"]
    if not keep:
        shutil.rmtree(workdir, ignore_errors=True)
    return run
