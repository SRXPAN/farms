from __future__ import annotations

import json
import subprocess
import sys
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import main as adapter


def _make_req(workdir: Path, **payload_overrides: object) -> adapter.AdapterRequest:
    payload: dict[str, object] = {
        "url": "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
        "max_height": 1080,
        "max_source_minutes": 45,
    }
    payload.update(payload_overrides)
    return adapter.AdapterRequest(
        job_id="src_pot",
        stage="ingestion",
        schema_version="1.1",
        workdir=str(workdir),
        payload=payload,
        dry_run=False,
    )


def test_pot_provider_url_from_payload_and_fallback_on_failure(monkeypatch, tmp_path: Path) -> None:
    cmds: list[list[str]] = []
    meta = {"title": "Short", "is_live": False, "duration": 60, "width": 1280, "height": 720, "acodec": "aac"}

    def fake_run(cmd, **kw):
        cmds.append(cmd)
        # Simulate bgutil failing on --dump-json, then succeeding on direct fallback.
        if "--dump-json" in cmd and "--extractor-args" in cmd:
            return subprocess.CompletedProcess(cmd, 1, stdout="", stderr="bgutil unreachable")
        if "--dump-json" in cmd:
            return subprocess.CompletedProcess(cmd, 0, stdout=json.dumps(meta), stderr="")
        out_path = Path(cmd[cmd.index("-o") + 1])
        out_path.write_bytes(b"mp4")
        return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")

    monkeypatch.setattr(adapter.subprocess, "run", fake_run)
    res = adapter.process_request(_make_req(tmp_path, pot_provider_url="http://127.0.0.1:4416"))
    assert res.ok is True
    assert len(cmds) == 3
    assert "--extractor-args" in cmds[0]
    assert "youtubepot-bgutilhttp:base_url=http://127.0.0.1:4416" in cmds[0]
    assert "--extractor-args" not in cmds[1]
    assert "--extractor-args" in cmds[2]


def test_pot_provider_url_from_env_in_cut_section(monkeypatch, tmp_path: Path) -> None:
    monkeypatch.setenv("YTDLP_POT_PROVIDER_URL", "http://127.0.0.1:4416")
    cmds: list[list[str]] = []

    def fake_run(cmd, **kw):
        cmds.append(cmd)
        Path(cmd[cmd.index("-o") + 1]).write_bytes(b"clip")
        return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")

    monkeypatch.setattr(adapter.subprocess, "run", fake_run)
    res = adapter.process_request(_make_req(tmp_path, mode="cut_section", start_ms=1000, end_ms=5000))
    assert res.ok is True
    assert len(cmds) == 1
    assert "--extractor-args" in cmds[0]
    assert "youtubepot-bgutilhttp:base_url=http://127.0.0.1:4416" in cmds[0]
