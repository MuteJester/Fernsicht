import os
import subprocess
from pathlib import Path

import pytest

REPO = Path(__file__).resolve().parents[2]


@pytest.fixture(scope="session")
def fernsicht_bin(tmp_path_factory):
    """Build the fernsicht CLI once for the strategy tests."""
    out = tmp_path_factory.mktemp("bin") / "fernsicht"
    subprocess.run(["go", "build", "-o", str(out), "./cmd/fernsicht"], cwd=REPO / "cli",
                   check=True, env=dict(os.environ, GOTOOLCHAIN="auto"))
    return str(out)
