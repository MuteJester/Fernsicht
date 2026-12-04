"""Smoke test for an installed platform wheel (run by CI on each OS).

    <venv python> smoke_installed.py <expected version>

Checks that the wheel put a working `fernsicht` binary next to the
interpreter, and that a blick loop run under it is recorded.
"""

from __future__ import annotations

import os
import subprocess
import sys
import sysconfig
import tempfile
from pathlib import Path


def main() -> int:
    want = sys.argv[1]
    exe = Path(sysconfig.get_path("scripts")) / ("fernsicht.exe" if os.name == "nt" else "fernsicht")
    if not exe.is_file():
        print(f"smoke: {exe} is missing", file=sys.stderr)
        return 1

    out = subprocess.run([str(exe), "--version"], capture_output=True, text=True, check=True).stdout
    print(out.splitlines()[0])
    if want not in out:
        print(f"smoke: --version does not mention {want}", file=sys.stderr)
        return 1

    loop = "from fernsicht import blick\nfor _ in blick(range(3), desc='smoke'): pass\n"
    with tempfile.TemporaryDirectory() as state:
        r = subprocess.run(
            [str(exe), "run", "--digest", "--state-dir", state, "--name", "smoke", "--",
             sys.executable, "-c", loop],
            capture_output=True, text=True, timeout=120,
        )
    print(r.stdout, end="")
    print(r.stderr, end="", file=sys.stderr)
    if r.returncode != 0 or "succeeded" not in r.stdout:
        print(f"smoke: run --digest exited {r.returncode} without a 'succeeded' digest", file=sys.stderr)
        return 1
    print("smoke: OK")
    return 0


if __name__ == "__main__":
    sys.exit(main())
