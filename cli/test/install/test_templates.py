"""The Homebrew formula and Scoop manifest render into valid files."""

from __future__ import annotations

import json
import re
import shutil
import subprocess
import sys
from pathlib import Path

import pytest

CLI = Path(__file__).resolve().parents[2]
RENDER = CLI / "dist-templates" / "render.sh"
ASSETS = ["fernsicht-darwin-amd64", "fernsicht-darwin-arm64", "fernsicht-linux-amd64",
          "fernsicht-linux-arm64", "fernsicht-windows-amd64.exe", "fernsicht-windows-arm64.exe"]

pytestmark = pytest.mark.skipif(sys.platform == "win32", reason="render.sh is POSIX sh")


def _sha(i: int) -> str:
    return f"{i:x}" * 64


@pytest.fixture
def rendered(tmp_path) -> Path:
    (tmp_path / "SHA256SUMS").write_text("".join(f"{_sha(i)[:64]}  {a}\n" for i, a in enumerate(ASSETS, 1)))
    subprocess.run(["sh", str(RENDER), str(tmp_path), "1.0.0", "cli/v1.0.0"], check=True,
                   capture_output=True)
    return tmp_path


def test_no_placeholders_left(rendered):
    for f in ("fernsicht.rb", "fernsicht.json"):
        assert not re.search(r"__[A-Z0-9_]+__", (rendered / f).read_text()), f


def test_scoop_manifest(rendered):
    m = json.loads((rendered / "fernsicht.json").read_text())
    assert m["version"] == "1.0.0"
    arch = m["architecture"]["64bit"]
    assert arch["url"].endswith("/download/cli/v1.0.0/fernsicht-windows-amd64.exe")
    assert arch["hash"] == _sha(5)[:64]
    arm = m["architecture"]["arm64"]
    assert arm["url"].endswith("/download/cli/v1.0.0/fernsicht-windows-arm64.exe")
    assert arm["hash"] == _sha(6)[:64]
    assert arm["bin"] == [["fernsicht-windows-arm64.exe", "fernsicht"]]
    auto = m["autoupdate"]["architecture"]["arm64"]
    assert auto["url"].endswith("fernsicht-windows-arm64.exe")
    assert "fernsicht-windows-arm64" in auto["hash"]["regex"]


def test_brew_formula(rendered):
    rb = (rendered / "fernsicht.rb").read_text()
    assert 'version "1.0.0"' in rb
    for i, asset in enumerate(ASSETS[:4], 1):
        url = f"/download/cli/v1.0.0/{asset}\""
        assert url in rb
        after = rb[rb.index(url):]
        assert after.split("sha256 \"", 1)[1].startswith(_sha(i)[:64]), asset
    if shutil.which("ruby"):
        subprocess.run(["ruby", "-c", str(rendered / "fernsicht.rb")], check=True, capture_output=True)


def test_missing_checksum_fails(tmp_path):
    (tmp_path / "SHA256SUMS").write_text(f"{_sha(1)}  fernsicht-linux-amd64\n")
    r = subprocess.run(["sh", str(RENDER), str(tmp_path), "1.0.0", "cli/v1.0.0"], capture_output=True,
                       text=True)
    assert r.returncode != 0
    assert "fernsicht-darwin-amd64" in r.stderr
