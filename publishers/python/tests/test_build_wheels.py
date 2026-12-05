"""Tests for build_wheels.py: platform wheels that carry the CLI binary."""

from __future__ import annotations

import base64
import csv
import hashlib
import io
import os
import platform
import shutil
import subprocess
import sys
import zipfile
from pathlib import Path

import pytest

HERE = Path(__file__).resolve().parent
PKG = HERE.parent
REPO = PKG.parent.parent
sys.path.insert(0, str(PKG))

import build_wheels  # noqa: E402

EXPECTED = {
    "fernsicht-linux-amd64": "manylinux_2_17_x86_64.manylinux2014_x86_64.musllinux_1_1_x86_64",
    "fernsicht-linux-arm64": "manylinux_2_17_aarch64.manylinux2014_aarch64.musllinux_1_1_aarch64",
    "fernsicht-darwin-amd64": "macosx_12_0_x86_64",
    "fernsicht-darwin-arm64": "macosx_12_0_arm64",
    "fernsicht-windows-amd64.exe": "win_amd64",
    "fernsicht-windows-arm64.exe": "win_arm64",
}


@pytest.fixture(scope="session")
def pure_wheel(tmp_path_factory) -> Path:
    out = tmp_path_factory.mktemp("pure")
    subprocess.run(
        [sys.executable, "-m", "pip", "wheel", "--no-deps", "-q", str(PKG), "-w", str(out)],
        check=True,
    )
    (whl,) = out.glob("*.whl")
    return whl


@pytest.fixture(scope="session")
def version(pure_wheel) -> str:
    return pure_wheel.name.split("-")[1]


@pytest.fixture(scope="session")
def fake_bins(tmp_path_factory) -> Path:
    d = tmp_path_factory.mktemp("bins")
    for name in EXPECTED:
        (d / name).write_bytes(b"\x7fELFfake")
    return d


@pytest.fixture(scope="session")
def wheels(pure_wheel, fake_bins, tmp_path_factory) -> dict[str, Path]:
    out = tmp_path_factory.mktemp("wheels")
    r = subprocess.run(
        [sys.executable, str(PKG / "build_wheels.py"), "--pure-wheel", str(pure_wheel),
         "--bin-dir", str(fake_bins), "--out", str(out)],
        capture_output=True, text=True, check=True,
    )
    printed = [Path(p) for p in r.stdout.split()]
    return {p.name: p for p in printed}


def test_platform_tags_table():
    assert build_wheels.PLATFORM_TAGS == EXPECTED


def test_wheel_names_and_tags(wheels, version):
    want = {f"fernsicht-{version}-py3-none-{tag}.whl": tag for tag in EXPECTED.values()}
    assert set(wheels) == set(want)
    for name, tag in want.items():
        with zipfile.ZipFile(wheels[name]) as z:
            wheel_meta = z.read(f"fernsicht-{version}.dist-info/WHEEL").decode()
        assert "Root-Is-Purelib: true" in wheel_meta
        tags = [ln.split(": ", 1)[1] for ln in wheel_meta.splitlines() if ln.startswith("Tag: ")]
        assert tags == [f"py3-none-{t}" for t in tag.split(".")]


def test_binary_is_a_script_with_exec_bit(wheels, version):
    for name, path in wheels.items():
        exe = "fernsicht.exe" if "win_" in name else "fernsicht"
        with zipfile.ZipFile(path) as z:
            info = z.getinfo(f"fernsicht-{version}.data/scripts/{exe}")
            assert info.external_attr >> 16 == 0o100755
            assert z.read(info) == b"\x7fELFfake"


def test_python_package_kept(wheels, pure_wheel, version):
    with zipfile.ZipFile(pure_wheel) as z:
        metadata = z.read(f"fernsicht-{version}.dist-info/METADATA")
    for path in wheels.values():
        with zipfile.ZipFile(path) as z:
            names = z.namelist()
            for f in ("fernsicht/__init__.py", "fernsicht/_blick.py", "fernsicht/py.typed"):
                assert f in names
            assert z.read(f"fernsicht-{version}.dist-info/METADATA") == metadata


def _digest(data: bytes) -> str:
    return "sha256=" + base64.urlsafe_b64encode(hashlib.sha256(data).digest()).rstrip(b"=").decode()


def test_record_matches_contents(wheels, version):
    record_name = f"fernsicht-{version}.dist-info/RECORD"
    for path in wheels.values():
        with zipfile.ZipFile(path) as z:
            rows = list(csv.reader(io.StringIO(z.read(record_name).decode())))
            names = [r[0] for r in rows]
            assert sorted(names) == sorted(z.namelist())
            assert len(names) == len(set(names))
            for name, digest, size in rows:
                if name == record_name:
                    assert digest == "" and size == ""
                    continue
                data = z.read(name)
                assert digest == _digest(data), name
                assert int(size) == len(data), name


def test_builds_are_repeatable(pure_wheel, fake_bins, wheels, tmp_path):
    again = build_wheels.build_platform_wheel(
        pure_wheel, fake_bins / "fernsicht-linux-amd64", EXPECTED["fernsicht-linux-amd64"], tmp_path)
    assert again.read_bytes() == wheels[again.name].read_bytes()


def test_missing_binary_fails(pure_wheel, tmp_path):
    empty = tmp_path / "empty"
    empty.mkdir()
    r = subprocess.run(
        [sys.executable, str(PKG / "build_wheels.py"), "--pure-wheel", str(pure_wheel),
         "--bin-dir", str(empty), "--out", str(tmp_path / "out")],
        capture_output=True, text=True,
    )
    assert r.returncode == 1
    assert "fernsicht-linux-amd64" in r.stderr


linux_amd64 = pytest.mark.skipif(
    not (sys.platform == "linux" and platform.machine() in ("x86_64", "AMD64") and shutil.which("go")),
    reason="needs Linux amd64 and Go",
)


@pytest.fixture(scope="module")
def venv_install(pure_wheel, version, tmp_path_factory):
    work = tmp_path_factory.mktemp("real")
    bins = work / "bins"
    bins.mkdir()
    env = dict(os.environ, CGO_ENABLED="0", GOOS="linux", GOARCH="amd64")
    subprocess.run(
        ["go", "build", "-trimpath", "-ldflags", f"-s -w -X main.version={version}",
         "-o", str(bins / "fernsicht-linux-amd64"), "./cmd/fernsicht"],
        cwd=REPO / "cli", env=env, check=True,
    )
    whl = build_wheels.build_platform_wheel(
        pure_wheel, bins / "fernsicht-linux-amd64", EXPECTED["fernsicht-linux-amd64"], work)
    venv = work / "venv"
    subprocess.run([sys.executable, "-m", "venv", str(venv)], check=True)
    subprocess.run([str(venv / "bin" / "pip"), "install", "-q", "--no-index", str(whl)], check=True)
    return venv


@linux_amd64
def test_installed_binary_runs(venv_install, version):
    out = subprocess.run([str(venv_install / "bin" / "fernsicht"), "--version"],
                         capture_output=True, text=True, check=True).stdout
    assert out.splitlines()[0] == f"fernsicht {version}"
    subprocess.run([str(venv_install / "bin" / "python"), "-c", "from fernsicht import blick"], check=True)


@linux_amd64
def test_uninstall_removes_binary(venv_install):
    exe = venv_install / "bin" / "fernsicht"
    assert exe.exists()
    subprocess.run([str(venv_install / "bin" / "pip"), "uninstall", "-y", "-q", "fernsicht"], check=True)
    assert not exe.exists()
