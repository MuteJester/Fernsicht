"""Scripted agents for the benchmark.

Each strategy runs the real job and the real commands an agent would issue,
on real timing, and records every tool call with the exact output the agent
would read. Only the decision policy is scripted.
"""
from __future__ import annotations

import json
import os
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

MAX_CALLS = 30  # guards a strategy loop against a bug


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


def _poll_tail(every: float, lines: int) -> Callable[[Ctx], None]:
    def strategy(c: Ctx) -> None:
        out, _ = c.tool(f"nohup {c.job} > job.log 2>&1 & echo $!")
        pid = out.strip().splitlines()[-1]
        for _ in range(MAX_CALLS):
            out, _ = c.tool(f"sleep {c.secs(every):g}; tail -n {lines} job.log; "
                            f"kill -0 {pid} 2>/dev/null || echo EXITED")
            if "EXITED" in out:
                return
    return strategy


def _foreground(c: Ctx) -> None:
    c.tool(f"{c.job} 2>&1")


def _start(c: Ctx) -> None:
    c.tool(f"fernsicht run -d --name job -- {c.job}")


def _fernsicht_wait(c: Ctx) -> None:
    _start(c)
    timeout = f"{max(1, round(100 * c.poll_scale))}s"
    for _ in range(MAX_CALLS):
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
    "foreground": _foreground,
    "fernsicht-wait": _fernsicht_wait,
    "fernsicht-wait-bg": _fernsicht_wait_bg,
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


def run_one(strategy: str, scenario: str, duration: float = 240, fernsicht: str = "fernsicht",
            poll_scale: float = 1.0, keep: bool = False) -> Run:
    """Run one strategy on one scenario in a fresh temp dir and return its call log."""
    script, fail_at = SCENARIOS[scenario]
    workdir = Path(tempfile.mkdtemp(prefix=f"fbench-{strategy}-{scenario}-"))
    for f in ("_common.py", "train.py", "pipeline.py"):
        shutil.copy(JOBS / f, workdir / f)
    env = {k: v for k, v in os.environ.items() if not k.startswith(("BENCH_", "FERNSICHT_"))}
    env.update(BENCH_DURATION=str(duration), FERNSICHT_STATE_DIR=str(workdir / "state"),
               PATH=os.path.dirname(os.path.abspath(fernsicht)) + os.pathsep + env.get("PATH", ""))
    if fail_at:
        env["BENCH_FAIL_AT"] = fail_at
    ctx = Ctx(workdir, f"python3 {workdir / script}", env, fernsicht, poll_scale)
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
