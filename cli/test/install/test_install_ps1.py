"""install.ps1 against a fake release served from 127.0.0.1 (Windows CI)."""

from __future__ import annotations

import functools
import hashlib
import http.server
import os
import shutil
import subprocess
import sys
import threading
from pathlib import Path

import pytest

CLI = Path(__file__).resolve().parents[2]
VERSION = "1.0.0"
ASSET = "fernsicht-windows-amd64.exe"
POWERSHELL = shutil.which("pwsh") or shutil.which("powershell")

pytestmark = pytest.mark.skipif(
    sys.platform != "win32" or not shutil.which("go") or not POWERSHELL,
    reason="install.ps1 runs on Windows; needs Go and PowerShell",
)


@pytest.fixture(scope="module")
def binary(tmp_path_factory) -> bytes:
    out = tmp_path_factory.mktemp("bin") / ASSET
    subprocess.run(
        ["go", "build", "-trimpath", "-ldflags", f"-s -w -X main.version={VERSION}", "-o", str(out),
         "./cmd/fernsicht"],
        cwd=CLI, env=dict(os.environ, CGO_ENABLED="0", GOOS="windows", GOARCH="amd64"), check=True,
    )
    return out.read_bytes()


def _install(tmp: Path, data: bytes, sums_of: bytes, asset: str = ASSET, arch: str = "") -> subprocess.CompletedProcess:
    rel = tmp / "rel" / "download" / "cli" / f"v{VERSION}"
    rel.mkdir(parents=True)
    (rel / asset).write_bytes(data)
    (rel / "SHA256SUMS").write_text(f"{hashlib.sha256(sums_of).hexdigest()}  {asset}\n")
    handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory=str(tmp / "rel"))
    handler.log_message = lambda *a, **k: None
    srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    env = dict(os.environ,
               BASE_URL=f"http://127.0.0.1:{srv.server_address[1]}",
               VERSION=f"cli/v{VERSION}",
               INSTALL_DIR=str(tmp / "inst"))
    if arch:
        env["FERNSICHT_ARCH"] = arch
    try:
        return subprocess.run(
            [POWERSHELL, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", str(CLI / "install.ps1")],
            env=env, capture_output=True, text=True, timeout=180,
        )
    finally:
        srv.shutdown()


def test_install_ps1_installs(tmp_path, binary):
    r = _install(tmp_path, binary, binary)
    assert r.returncode == 0, r.stdout + r.stderr
    exe = tmp_path / "inst" / "fernsicht.exe"
    out = subprocess.run([str(exe), "--version"], capture_output=True, text=True, check=True).stdout
    assert out.splitlines()[0] == f"fernsicht {VERSION}"


def test_install_ps1_picks_the_arm64_binary(tmp_path, binary):
    # ARCH stands in for an ARM64 machine; the file served is the amd64
    # build under the arm64 name, so it still runs here.
    r = _install(tmp_path, binary, binary, asset="fernsicht-windows-arm64.exe", arch="arm64")
    assert r.returncode == 0, r.stdout + r.stderr
    assert "fernsicht-windows-arm64.exe" in r.stdout
    assert (tmp_path / "inst" / "fernsicht.exe").exists()


def test_install_ps1_refuses_bad_checksum(tmp_path, binary):
    tampered = bytearray(binary)
    tampered[len(tampered) // 2] ^= 0xFF
    r = _install(tmp_path, bytes(tampered), binary)
    assert r.returncode != 0
    assert not (tmp_path / "inst" / "fernsicht.exe").exists()
