"""Turn benchmark call logs into costs and a Markdown summary.

    python3 bench/report.py bench/results/runs.jsonl > bench/results/summary.md

Cost model (estimates, stated in the summary):
- an agent reads each tool output, cut at OUTPUT_CAP characters the way
  agent shells truncate long output; tokens = ceil(UTF-8 bytes / 4);
- every tool call also costs CALL_TOKENS for the request itself;
- every turn (tool call or notification) re-reads the whole context,
  which starts at BASE_CONTEXT tokens and grows by what was read.
"""
from __future__ import annotations

import json
import math
import re
import statistics
import sys

OUTPUT_CAP = 30_000  # characters; Claude Code's default Bash output limit (middle-truncated)
CALL_TOKENS = 40
BASE_CONTEXT = 20_000
FOREGROUND_LIMIT = 600  # seconds; the longest foreground command Claude Code allows

EXPECTED_CODE = {"train-ok": 0, "train-oom": 1, "pipeline-fail": 1}
ERROR_TEXT = {"train-oom": "CUDA out of memory", "pipeline-fail": "MissingInputException"}
POLLING = ("poll-tail-30", "poll-tail-60", "wait-pid-100")
NATIVE_BG = ("bg-native", "bg-native-tail")
BASELINES = POLLING + NATIVE_BG + ("foreground",)
FERNSICHT = ("fernsicht-wait", "fernsicht-wait-bg", "fernsicht-digest-bg", "fernsicht-watch")
ORDER = BASELINES + FERNSICHT
LOOPED_100 = ("wait-pid-100", "fernsicht-wait")  # repeat a 100 s bounded wait

# What tells each strategy that the job has ended. Polling only knows at its
# own stop condition; a "still running" wait timeout (exit 4) is not news.
_OUTCOME = re.compile(r"succeeded|FAILED|canceled|\blost\b|Exit code (?!4\b)\d+")


def _reveals(strategy: str, out: str) -> bool:
    if strategy in POLLING:
        return "EXITED" in out
    if strategy in NATIVE_BG or strategy in ("fernsicht-wait-bg", "fernsicht-digest-bg"):
        return "completed (exit" in out
    if strategy == "foreground":
        return True
    return bool(_OUTCOME.search(out))


def _cap(out: str) -> str:
    """Cut long output in the middle, keeping its start and its end."""
    if len(out) <= OUTPUT_CAP:
        return out
    half = OUTPUT_CAP // 2
    return out[:half] + out[-half:]


def _tokens(c: dict) -> int:
    return math.ceil(len(_cap(c["output"]).encode("utf-8")) / 4) + (CALL_TOKENS if c["kind"] == "tool" else 0)


def _model(toks: list[int]) -> dict:
    """Turns, tokens read and re-read tokens for a sequence of per-turn token counts."""
    ctx = reread = 0
    for t in toks:
        ctx += t
        reread += BASE_CONTEXT + ctx
    return {"turns": len(toks), "context_tokens": ctx, "reread_tokens": reread}


def extrapolate(run: dict, seconds: float) -> dict | None:
    """Costs of the same strategy on a job of the given length, from the measured output sizes.

    Polling repeats its middle call once per interval, the bounded wait loop
    once per 100 s timeout; the other strategies do not grow with the job.
    Foreground is impossible past FOREGROUND_LIMIT and returns None.
    """
    toks = [_tokens(c) for c in run["calls"]]
    strategy = run["strategy"]
    first, mid, last = toks[0], toks[1:-1], toks[-1]
    if strategy.startswith("poll-tail-"):
        n = math.ceil(seconds / int(strategy.rsplit("-", 1)[1]))
        toks = [first] + [round(statistics.median(mid)) if mid else last] * (n - 1) + [last]
    elif strategy in LOOPED_100:
        k = math.ceil(seconds / 100)
        toks = [first] + [round(statistics.median(mid)) if mid else last] * (k - 1) + [last]
    elif strategy == "foreground" and seconds > FOREGROUND_LIMIT:
        return None
    return _model(toks)


def cost(run: dict) -> dict:
    """Costs of one run under the model above."""
    tool_calls = turns = context_bytes = context_tokens = reread = 0
    detect_at = None
    tail_text = []
    for c in run["calls"]:
        out = _cap(c["output"])
        b = len(out.encode("utf-8"))
        tokens = math.ceil(b / 4) + (CALL_TOKENS if c["kind"] == "tool" else 0)
        turns += 1
        tool_calls += c["kind"] == "tool"
        context_bytes += b
        context_tokens += tokens
        reread += BASE_CONTEXT + context_tokens
        end = run.get("job_end")
        if detect_at is None and end is not None and c["t"] >= end and _reveals(run["strategy"], out):
            detect_at = c["t"]
        tail_text.append(out)
    seen = "".join(tail_text)  # everything the agent read, including just before the outcome line
    scenario = run["scenario"]
    correct = detect_at is not None and run.get("job_code") == EXPECTED_CODE[scenario]
    if scenario in ERROR_TEXT:
        correct = correct and ERROR_TEXT[scenario] in seen
    return {
        "tool_calls": tool_calls,
        "turns": turns,
        "context_bytes": context_bytes,
        "context_tokens": context_tokens,
        "reread_tokens": reread,
        "detect_sec": round(detect_at - run["job_end"], 1) if detect_at is not None else None,
        "correct": correct,
    }


def _n(v) -> str:
    return "–" if v is None else f"{v:,}" if isinstance(v, int) else f"{v:g}"


def _median(vals):
    vals = [v for v in vals if v is not None]
    if not vals:
        return None
    m = statistics.median(vals)
    return round(m) if all(isinstance(v, int) for v in vals) else round(m, 1)


def summary(runs: list[dict]) -> str:
    out = ["# Scripted-agent benchmark", "",
           "Real jobs and real commands on real timing; only the agent's decisions are scripted.",
           "Each cell is the median over the repetitions; polling starts at a random point of its interval.",
           f"Token figures are estimates: ceil(bytes/4) per output (longer than {OUTPUT_CAP:,} characters: cut in the middle),",
           f"{CALL_TOKENS} tokens per tool call, and a context that starts at {BASE_CONTEXT:,} tokens and",
           "is re-read on every turn. Re-read tokens are what a long wait mostly costs; with prompt",
           "caching most of them are cache reads, billed at a fraction of fresh input, so compare",
           "ratios rather than reading them as a bill.", ""]
    grouped: dict[str, dict[str, list[dict]]] = {}
    for r in runs:
        grouped.setdefault(r["scenario"], {}).setdefault(r["strategy"], []).append(cost(r))
    by_scn: dict[str, dict[str, dict]] = {}
    for scn, strats in grouped.items():
        for s, cs in strats.items():
            m = {k: _median([c[k] for c in cs]) for k in cs[0] if k != "correct"}
            m["correct"] = all(c["correct"] for c in cs)
            m["n"], m["ok"] = len(cs), sum(c["correct"] for c in cs)
            by_scn.setdefault(scn, {})[s] = m
    for scn in ("train-ok", "train-oom", "pipeline-fail"):
        if scn not in by_scn:
            continue
        rows = by_scn[scn]
        out += [f"## {scn}", "",
                "| strategy | tool calls | turns | tokens read | re-read tokens | noticed after (s) | correct |",
                "|---|---:|---:|---:|---:|---:|:---:|"]
        for s in ORDER:
            if s in rows:
                c = rows[s]
                out.append(f"| {s} | {c['tool_calls']} | {c['turns']} | {_n(c['context_tokens'])} | "
                           f"{_n(c['reread_tokens'])} | {_n(c['detect_sec'])} | {c['ok']}/{c['n']} |")
        fern = [rows[s] for s in FERNSICHT if s in rows and rows[s]["correct"]]
        for label, names in (("polling or bounded wait", POLLING), ("native background + notice", NATIVE_BG),
                             ("foreground (only under 10 min)", ("foreground",))):
            base = [rows[s] for s in names if s in rows and rows[s]["correct"]]
            if base and fern:
                b = min(base, key=lambda c: c["reread_tokens"])
                f = min(fern, key=lambda c: c["reread_tokens"])
                out.append(f"\nBest fernsicht strategy vs best {label}: "
                           f"{f['reread_tokens'] / b['reread_tokens']:.2f}× the re-read tokens, "
                           f"{f['context_tokens'] / max(1, b['context_tokens']):.2f}× the tokens read.")
        out.append("")
    ref: dict[str, dict] = {}
    for s in ORDER:  # the repetition with the median re-read cost stands for its strategy
        reps = sorted((r for r in runs if r["scenario"] == "train-ok" and r["strategy"] == s),
                      key=lambda r: cost(r)["reread_tokens"])
        if reps:
            ref[s] = reps[len(reps) // 2]
    if ref:
        out += ["## Extrapolated to longer jobs", "",
                "From the measured train-ok outputs: polling repeats once per interval, the bounded",
                f"waits once per 100 s; foreground is impossible past {FOREGROUND_LIMIT // 60} minutes. A background",
                "command with a completion notice (native or fernsicht) does not grow with the job, as long",
                "as the agent's tool offers one. Estimates, not runs; watch assumes no stall events.", "",
                "| strategy | 30 min: turns | 30 min: re-read tokens | 2 h: turns | 2 h: re-read tokens |",
                "|---|---:|---:|---:|---:|"]
        for s in ORDER:
            if s not in ref:
                continue
            cells = []
            for secs in (1800, 7200):
                e = extrapolate(ref[s], secs)
                cells += ["not possible", "–"] if e is None else [_n(e["turns"]), _n(e["reread_tokens"])]
            out.append(f"| {s} | " + " | ".join(cells) + " |")
        out.append("")
    return "\n".join(out)


def main() -> int:
    runs = [json.loads(l) for l in open(sys.argv[1]) if l.strip()]
    print(summary(runs))
    return 0


if __name__ == "__main__":
    sys.exit(main())
