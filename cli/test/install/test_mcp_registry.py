"""server.json (the MCP registry listing) agrees with the PyPI package."""

from __future__ import annotations

import json
import re
from pathlib import Path

REPO = Path(__file__).resolve().parents[3]


def test_server_json_matches_the_package():
    s = json.loads((REPO / "server.json").read_text())
    py = (REPO / "publishers/python/pyproject.toml").read_text()
    version = re.search(r'^version = "([^"]+)"', py, re.M).group(1)
    name = re.search(r'^name = "([^"]+)"', py, re.M).group(1)
    assert s["$schema"].startswith("https://static.modelcontextprotocol.io/schemas/")
    # GitHub OIDC publishing allows io.github.<owner>/..., owner as GitHub spells it.
    assert s["name"] == "io.github.MuteJester/fernsicht"
    assert re.fullmatch(r"[a-zA-Z0-9.-]+/[a-zA-Z0-9._-]+", s["name"])
    assert 1 <= len(s["description"]) <= 100
    assert s["version"] == version
    assert s["repository"] == {"url": "https://github.com/MuteJester/Fernsicht", "source": "github"}
    (pkg,) = s["packages"]
    assert pkg["registryType"] == "pypi" and pkg["identifier"] == name and pkg["version"] == version
    assert pkg["transport"] == {"type": "stdio"}
    assert pkg["runtimeHint"] == "uvx"
    assert pkg["packageArguments"] == [{"type": "positional", "value": "mcp"}]
    # The registry proves PyPI ownership by this line in the package README.
    readme = (REPO / "publishers/python/README.md").read_text()
    assert f"<!-- mcp-name: {s['name']} -->" in readme


def test_registry_publish_runs_after_pypi():
    wf = (REPO / ".github/workflows/python-release.yml").read_text()
    job = wf[wf.index("\n  mcp-registry:"):]
    assert "needs: [preflight, publish]" in job or "needs: publish" in job
    assert "id-token: write" in job
    assert "./mcp-publisher login github-oidc" in job and "./mcp-publisher publish" in job
    assert "cosign verify-blob" in job


def test_server_json_version_checked_before_pypi():
    """PyPI cannot be undone: a stale server.json must fail the release first."""
    wf = (REPO / ".github/workflows/python-release.yml").read_text()
    preflight = wf[wf.index("\n  preflight:"):wf.index("\n  build:")]
    assert "server.json" in preflight
    job = wf[wf.index("\n  mcp-registry:"):]
    assert "for i in 1 2 3" in job, "publish is retried: PyPI's API can lag an upload"
