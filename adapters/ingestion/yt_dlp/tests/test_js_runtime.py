"""The standalone adapter must work both with Node on PATH and on a minimal CPU machine."""

import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import main as adapter


def test_node_runtime_respects_environment_and_keeps_stdin_proxy_private(monkeypatch):
    calls = []

    def run(cmd, **kwargs):
        calls.append((cmd, kwargs))
        return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")

    monkeypatch.setattr(adapter.subprocess, "run", run)
    monkeypatch.setattr(adapter.shutil, "which", lambda n: "node.exe" if n == "node" else None)
    adapter.run_ytdlp(["--simulate"], pot_url="http://127.0.0.1:4416")
    cmd, _ = calls[-1]
    assert cmd[cmd.index("--js-runtimes") + 1] == "node"
    assert "--ignore-config" in cmd and "--remote-components" not in cmd
    secret = "http://operator:password@localhost:1080"
    adapter.run_ytdlp(["--simulate"], proxy=secret)
    cmd, kwargs = calls[-1]
    assert "--js-runtimes" in cmd and secret not in " ".join(cmd)
    assert secret in kwargs["input"]

    monkeypatch.setattr(adapter.shutil, "which", lambda _: None)
    adapter.run_ytdlp(["--simulate"])
    assert "--js-runtimes" not in calls[-1][0]
