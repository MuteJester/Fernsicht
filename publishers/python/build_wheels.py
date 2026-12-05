#!/usr/bin/env python3
"""Turn the pure fernsicht wheel into platform wheels that carry the CLI.

Each platform wheel holds the same Python package plus the static
``fernsicht`` binary as a wheel script (``<name>.data/scripts/``), so
pip, uv and pipx put the binary itself on PATH with no Python shim.

    python3 build_wheels.py --pure-wheel dist/fernsicht-1.0.0-py3-none-any.whl \
        --bin-dir ../../cli/dist --out dist

Stdlib only. Output is byte-for-byte repeatable for the same inputs.
"""

from __future__ import annotations

import argparse
import base64
import hashlib
import sys
import zipfile
from pathlib import Path

# Binary file name (cli/Makefile PLATFORMS) -> wheel platform tag.
# Go 1.26 needs macOS 12; Go binaries here are static (CGO_ENABLED=0),
# so one Linux wheel serves both glibc and musl.
PLATFORM_TAGS: dict[str, str] = {
    "fernsicht-linux-amd64": "manylinux_2_17_x86_64.manylinux2014_x86_64.musllinux_1_1_x86_64",
    "fernsicht-linux-arm64": "manylinux_2_17_aarch64.manylinux2014_aarch64.musllinux_1_1_aarch64",
    "fernsicht-darwin-amd64": "macosx_12_0_x86_64",
    "fernsicht-darwin-arm64": "macosx_12_0_arm64",
    "fernsicht-windows-amd64.exe": "win_amd64",
    "fernsicht-windows-arm64.exe": "win_arm64",
}

_EPOCH = (1980, 1, 1, 0, 0, 0)
_FILE_MODE = 0o100644
_EXEC_MODE = 0o100755


def _record_hash(data: bytes) -> str:
    digest = hashlib.sha256(data).digest()
    return "sha256=" + base64.urlsafe_b64encode(digest).rstrip(b"=").decode()


def _add(z: zipfile.ZipFile, name: str, data: bytes, mode: int, record: list[str]) -> None:
    info = zipfile.ZipInfo(name, date_time=_EPOCH)
    info.external_attr = mode << 16
    info.compress_type = zipfile.ZIP_DEFLATED
    z.writestr(info, data)
    record.append(f"{name},{_record_hash(data)},{len(data)}")


def build_platform_wheel(pure: Path, binary: Path, platform_tag: str, out: Path) -> Path:
    """Write the platform wheel for one binary and return its path."""
    dist, version = pure.name.split("-")[:2]
    dist_info = f"{dist}-{version}.dist-info"
    exe = "fernsicht.exe" if binary.name.endswith(".exe") else "fernsicht"
    out.mkdir(parents=True, exist_ok=True)
    target = out / f"{dist}-{version}-py3-none-{platform_tag}.whl"

    with zipfile.ZipFile(pure) as src:
        wheel_meta = src.read(f"{dist_info}/WHEEL").decode()
        entries = [
            (i.filename, src.read(i))
            for i in src.infolist()
            if i.filename not in (f"{dist_info}/WHEEL", f"{dist_info}/RECORD")
            and not i.is_dir()
        ]

    generator = next(
        (ln for ln in wheel_meta.splitlines() if ln.startswith("Generator: ")),
        "Generator: fernsicht build_wheels",
    )
    new_meta = "Wheel-Version: 1.0\n" + generator + "\nRoot-Is-Purelib: true\n" + "".join(
        f"Tag: py3-none-{t}\n" for t in platform_tag.split(".")
    )

    record: list[str] = []
    with zipfile.ZipFile(target, "w") as z:
        for name, data in entries:
            _add(z, name, data, _FILE_MODE, record)
        _add(z, f"{dist}-{version}.data/scripts/{exe}", binary.read_bytes(), _EXEC_MODE, record)
        _add(z, f"{dist_info}/WHEEL", new_meta.encode(), _FILE_MODE, record)
        record.append(f"{dist_info}/RECORD,,")
        info = zipfile.ZipInfo(f"{dist_info}/RECORD", date_time=_EPOCH)
        info.external_attr = _FILE_MODE << 16
        info.compress_type = zipfile.ZIP_DEFLATED
        z.writestr(info, "\n".join(record) + "\n")
    return target


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--pure-wheel", type=Path, required=True)
    ap.add_argument("--bin-dir", type=Path, required=True)
    ap.add_argument("--out", type=Path, required=True)
    args = ap.parse_args(argv)

    missing = [n for n in PLATFORM_TAGS if not (args.bin_dir / n).is_file()]
    if missing:
        print(f"build_wheels: missing binaries in {args.bin_dir}: {', '.join(missing)}",
              file=sys.stderr)
        return 1
    for name, tag in PLATFORM_TAGS.items():
        print(build_platform_wheel(args.pure_wheel, args.bin_dir / name, tag, args.out))
    return 0


if __name__ == "__main__":
    sys.exit(main())
