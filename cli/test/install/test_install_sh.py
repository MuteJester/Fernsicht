"""install.sh against a fake release served from 127.0.0.1.

Proves the curl path works for 1.0 without cutting a release:
checksums are verified with cosign absent, a bad checksum refuses,
and the installed binary reports the release version.

    python3 -m pytest cli/test/install -q      (Linux or macOS, needs Go)
"""

from __future__ import annotations

import functools
import hashlib
import http.server
import os
import platform
import shutil
import subprocess
import sys
import threading
from pathlib import Path

import pytest

CLI = Path(__file__).resolve().parents[2]
VERSION = "1.0.0"

pytestmark = pytest.mark.skipif(
    sys.platform not in ("linux", "darwin") or not shutil.which("go"),
    reason="install.sh is for Linux and macOS; needs Go to build the binary",
)


def _asset() -> str:
    os_name = "darwin" if sys.platform == "darwin" else "linux"
    arch = {"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}[platform.machine().lower()]
    return f"fernsicht-{os_name}-{arch}"


@pytest.fixture(scope="module")
def binary(tmp_path_factory) -> bytes:
    out = tmp_path_factory.mktemp("bin") / "fernsicht"
    subprocess.run(
        ["go", "build", "-trimpath", "-ldflags", f"-s -w -X main.version={VERSION}", "-o", str(out),
         "./cmd/fernsicht"],
        cwd=CLI, env=dict(os.environ, CGO_ENABLED="0"), check=True,
    )
    return out.read_bytes()


def _serve(root: Path):
    handler = functools.partial(http.server.SimpleHTTPRequestHandler, directory=str(root))
    handler.log_message = lambda *a, **k: None
    srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), handler)
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv


def _release(tmp: Path, data: bytes, sums_of: bytes) -> http.server.ThreadingHTTPServer:
    rel = tmp / "rel" / "download" / "cli" / f"v{VERSION}"
    rel.mkdir(parents=True)
    (rel / _asset()).write_bytes(data)
    (rel / "SHA256SUMS").write_text(f"{hashlib.sha256(sums_of).hexdigest()}  {_asset()}\n")
    return _serve(tmp / "rel")


def _run_install(tmp: Path, srv) -> subprocess.CompletedProcess:
    # PATH without cosign: the script must still verify SHA256.
    path = os.pathsep.join(p for p in ("/usr/bin", "/bin", "/usr/sbin", "/sbin")
                           if not (Path(p) / "cosign").exists())
    env = {
        "PATH": path,
        "HOME": str(tmp / "home"),
        "BASE_URL": f"http://127.0.0.1:{srv.server_address[1]}",
        "VERSION": f"cli/v{VERSION}",
        "INSTALL_DIR": str(tmp / "inst"),
        "NO_COLOR": "1",
    }
    (tmp / "home").mkdir()
    (tmp / "inst").mkdir()
    return subprocess.run(["sh", str(CLI / "install.sh")], env=env, capture_output=True, text=True,
                          timeout=120)


def test_install_sh_installs(tmp_path, binary):
    srv = _release(tmp_path, binary, binary)
    try:
        r = _run_install(tmp_path, srv)
    finally:
        srv.shutdown()
    assert r.returncode == 0, r.stdout + r.stderr
    exe = tmp_path / "inst" / "fernsicht"
    out = subprocess.run([str(exe), "--version"], capture_output=True, text=True, check=True).stdout
    assert out.splitlines()[0] == f"fernsicht {VERSION}"


def test_install_sh_refuses_bad_checksum(tmp_path, binary):
    tampered = bytearray(binary)
    tampered[len(tampered) // 2] ^= 0xFF
    srv = _release(tmp_path, bytes(tampered), binary)
    try:
        r = _run_install(tmp_path, srv)
    finally:
        srv.shutdown()
    assert r.returncode != 0
    assert not (tmp_path / "inst" / "fernsicht").exists()
    assert list((tmp_path / "inst").iterdir()) == []
