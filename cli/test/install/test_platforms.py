"""Every list of release binaries names the same platforms."""

from __future__ import annotations

import re
from pathlib import Path

CLI = Path(__file__).resolve().parents[2]
REPO = CLI.parent


def _makefile_binaries() -> set[str]:
    m = re.search(r"^PLATFORMS := (.+)$", (CLI / "Makefile").read_text(), re.M)
    assert m, "PLATFORMS not found in cli/Makefile"
    out = set()
    for plat in m.group(1).split():
        os_, arch = plat.split("/")
        out.add(f"fernsicht-{os_}-{arch}" + (".exe" if os_ == "windows" else ""))
    return out


def test_release_lists_match_the_makefile():
    want = _makefile_binaries()
    assert "fernsicht-windows-arm64.exe" in want
    wf = (REPO / ".github/workflows/cli-release.yml").read_text()
    lists = re.findall(r"\(\n((?:\s+[\w.\-\"${}]+(?: \\)?\n)+)\s+\)", wf)
    lists += re.findall(r"sha256sum \\\n((?:\s+[\w.\-]+ \\\n)+)", wf)
    found = 0
    for block in lists:
        names = {w.strip().rstrip("\\").strip() for w in block.splitlines()}
        bins = {n for n in names if n.startswith("fernsicht-")}
        if bins:
            found += 1
            assert bins == want, f"cli-release.yml list {sorted(bins)} != Makefile {sorted(want)}"
    assert found >= 3, f"found {found} binary lists in cli-release.yml"
    wheels = (REPO / "publishers/python/build_wheels.py").read_text()
    assert set(re.findall(r'"(fernsicht-[\w.\-]+)":', wheels)) == want
    render = (CLI / "dist-templates/render.sh").read_text()
    assert set(re.findall(r"sha_of (fernsicht-[\w.\-]+)\)", render)) == want
