from __future__ import annotations

import json
import os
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
        job_id="src_demo",
        stage="ingestion",
        schema_version="1.1",
        workdir=str(workdir),
        payload=payload,
        dry_run=False,
    )


def test_dry_run_stdin_protocol_subprocess(tmp_path: Path) -> None:
    req = _make_req(tmp_path)
    req.dry_run = True
    proc = subprocess.run(
        [sys.executable, str(Path(__file__).resolve().parents[1] / "main.py")],
        input=req.model_dump_json() + "\n",
        capture_output=True,
        text=True,
        check=False,
    )
    assert proc.returncode == 0
    lines = [json.loads(line) for line in proc.stdout.strip().splitlines()]
    assert len(lines) == 3
    assert lines[0]["type"] == "event" and lines[0]["status"] == "RUNNING"
    assert lines[1]["type"] == "event" and lines[1]["status"] == "DONE"
    assert lines[2]["type"] == "result" and lines[2]["ok"] is True
    assert lines[2]["data"]["dry_run"] is True


def test_strips_proxy_env_and_passes_empty_proxy(monkeypatch, tmp_path: Path) -> None:
    monkeypatch.setenv("HTTP_PROXY", "http://secret:pass@1.2.3.4:8080")
    monkeypatch.setenv("HTTPS_PROXY", "https://secret:pass@1.2.3.4:8080")
    monkeypatch.setenv("all_proxy", "socks5://1.2.3.4:1080")

    captured: list[tuple[list[str], dict[str, str]]] = []

    def fake_run(cmd, env=None, capture_output=True, text=True, check=False):
        captured.append((cmd, env or {}))
        return subprocess.CompletedProcess(cmd, 0, stdout=json.dumps({"is_live": True}), stderr="")

    monkeypatch.setattr(adapter.subprocess, "run", fake_run)
    res = adapter.process_request(_make_req(tmp_path))
    assert res.ok is False and res.error_code == "INVALID_MEDIA"
    assert len(captured) == 1
    cmd, env = captured[0]
    assert "--proxy" in cmd and cmd[cmd.index("--proxy") + 1] == ""
    for key in adapter.PROXY_ENV_KEYS:
        assert key not in env


def test_metadata_proxy_is_only_passed_by_stdin(monkeypatch, tmp_path):
    proxy = "http://login:unique-test-credential@127.0.0.1:8123"
    monkeypatch.setenv("HTTPS_PROXY", proxy)

    def invoke(cmd, **kwargs):
        assert cmd[cmd.index("--config-locations") + 1] == "-"
        assert proxy not in str(cmd) and proxy not in str(kwargs["env"])
        assert proxy in kwargs["input"]
        return subprocess.CompletedProcess(cmd, 1, stdout="", stderr=proxy)

    monkeypatch.setattr(adapter.subprocess, "run", invoke)
    result = adapter.process_request(_make_req(tmp_path, mode="metrics", proxy=proxy))
    assert not result.ok and proxy not in result.model_dump_json()


def test_rejects_live_silent_and_overlong(monkeypatch, tmp_path: Path) -> None:
    cases = [
        {"title": "Live", "is_live": True, "duration": 60, "acodec": "aac"},
        {"title": "Silent", "is_live": False, "duration": 200, "acodec": "none", "formats": [{"acodec": "none"}]},
        {"title": "Too long", "is_live": False, "duration": 46 * 60, "acodec": "aac"},
    ]
    for meta in cases:
        monkeypatch.setattr(
            adapter.subprocess,
            "run",
            lambda cmd, _m=meta, **kw: subprocess.CompletedProcess(cmd, 0, stdout=json.dumps(_m), stderr=""),
        )
        res = adapter.process_request(_make_req(tmp_path))
        assert res.ok is False and res.error_code == "INVALID_MEDIA"


def test_audio_first_for_long_video(monkeypatch, tmp_path: Path) -> None:
    meta = {
        "title": "Long Podcast",
        "is_live": False,
        "duration": 600,
        "width": 1920,
        "height": 1080,
        "acodec": "opus",
    }

    def fake_run(cmd, **kw):
        if "--dump-json" in cmd:
            return subprocess.CompletedProcess(cmd, 0, stdout=json.dumps(meta), stderr="")
        if "-f" in cmd and cmd[cmd.index("-f") + 1] == "ba":
            out_tpl = Path(cmd[cmd.index("-o") + 1])
            part = out_tpl.parent / "audio.webm.part"
            part.write_bytes(b"webm-audio-bytes")
            return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")
        if "--download-sections" in cmd:
            out_tpl = Path(cmd[cmd.index("-o") + 1])
            out_tpl.write_bytes(b"mp4-probe")
            return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")
        return subprocess.CompletedProcess(cmd, 1, stdout="", stderr="unexpected")

    monkeypatch.setattr(adapter.subprocess, "run", fake_run)
    res = adapter.process_request(_make_req(tmp_path))
    assert res.ok is True and res.data is not None
    assert res.data["audio_first"] is True
    assert Path(res.data["audio_path"]).name == "audio.webm"
    assert Path(res.data["audio_path"]).exists()
    assert not (tmp_path / "audio.webm.part").exists()
    assert Path(res.data["probe_path"]).name == "probe.mp4"


def test_short_video_downloads_capped_mp4(monkeypatch, tmp_path: Path) -> None:
    meta = {
        "title": "Short Essay",
        "is_live": False,
        "duration": 120,
        "width": 1920,
        "height": 1080,
        "acodec": "aac",
    }
    cmds: list[list[str]] = []

    def fake_run(cmd, **kw):
        cmds.append(cmd)
        if "--dump-json" in cmd:
            return subprocess.CompletedProcess(cmd, 0, stdout=json.dumps(meta), stderr="")
        out_path = Path(cmd[cmd.index("-o") + 1])
        out_path.write_bytes(b"mp4-full-video")
        return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")

    monkeypatch.setattr(adapter.subprocess, "run", fake_run)
    res = adapter.process_request(_make_req(tmp_path))
    assert res.ok is True and res.data is not None
    assert res.data["audio_first"] is False
    assert Path(res.data["media_path"]).name == "source.mp4"
    assert any("height<=1080" in arg for cmd in cmds for arg in cmd)
    assert os.path.exists(res.data["media_path"])


def test_cut_section_uses_core_pad_and_reports_section_start(monkeypatch, tmp_path: Path) -> None:
    """Regression (audit B2): the section start must equal the core's max(0, start - pad_ms)."""
    cmds: list[list[str]] = []

    def fake_run(cmd, **kw):
        cmds.append(cmd)
        Path(cmd[cmd.index("-o") + 1]).write_bytes(b"mp4-clip")
        return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")

    monkeypatch.setattr(adapter.subprocess, "run", fake_run)
    req = _make_req(tmp_path, mode="cut_section", start_ms=30_250, end_ms=60_000, pad_ms=1000, clip_id="clip_a")
    res = adapter.process_request(req)
    assert res.ok is True and res.data is not None
    assert res.data["section_start_ms"] == 29_250
    assert res.data["section_end_ms"] == 61_000
    section = cmds[0][cmds[0].index("--download-sections") + 1]
    assert section == "*29.250-61.000"  # millisecond precision, no 10 ms rounding drift
    assert Path(res.data["clip_path"]).name == "clip.mp4"


def test_cut_section_clamps_start_at_zero_and_rejects_empty_range(monkeypatch, tmp_path: Path) -> None:
    assert adapter.section_bounds_ms({"start_ms": 400, "end_ms": 20_000, "pad_ms": 1000}) == (0, 21_000)
    bad = adapter.process_request(_make_req(tmp_path, mode="cut_section", start_ms=5000, end_ms=5000))
    assert bad.ok is False and bad.error_code == "INVALID_MEDIA"


def test_utf8_stdio_even_when_parent_forces_cp1251(tmp_path: Path) -> None:
    """Bug: Ukrainian step_label arrived garbled in the Workbench live log on Windows."""
    req = _make_req(tmp_path)
    req.dry_run = True
    env = {k: v for k, v in os.environ.items() if k.upper() not in {"PYTHONUTF8", "PYTHONIOENCODING"}}
    env["PYTHONIOENCODING"] = "cp1251"
    proc = subprocess.run(
        [sys.executable, str(Path(__file__).resolve().parents[1] / "main.py")],
        input=req.model_dump_json().encode("utf-8"),
        capture_output=True,
        env=env,
        check=False,
    )
    assert proc.returncode == 0, proc.stderr
    out = proc.stdout.decode("utf-8")  # must be valid UTF-8 whatever the inherited code page
    assert "dry-run завершено" in out


def test_has_audio_stream_youtube_dash_shapes() -> None:
    """Regression B6 (adapter side): DASH keeps audio in a separate format entry."""
    dash = {
        "acodec": None,
        "requested_formats": [{"vcodec": "avc1.640028", "acodec": "none"}, {"vcodec": "none", "acodec": "opus"}],
        "formats": [{"vcodec": "avc1", "acodec": "none"}],
    }
    assert adapter.has_audio_stream(dash) is True
    only_formats = {"formats": [{"vcodec": "vp9", "acodec": "none"}, {"vcodec": "none", "acodec": "mp4a.40.2"}]}
    assert adapter.has_audio_stream(only_formats) is True
    silent = {"acodec": "none", "requested_formats": [{"acodec": "none"}], "formats": [{"acodec": "none"}]}
    assert adapter.has_audio_stream(silent) is False


def test_zero_limit_accepts_any_duration(monkeypatch, tmp_path: Path) -> None:
    meta = {"title": "Three hours", "is_live": False, "duration": 3 * 3600, "acodec": "none", "formats": [{"acodec": "none"}]}
    monkeypatch.setattr(
        adapter.subprocess, "run",
        lambda cmd, **kw: subprocess.CompletedProcess(cmd, 0, stdout=json.dumps(meta), stderr=""),
    )
    req = _make_req(tmp_path)
    req.payload["max_source_minutes"] = 0
    res = adapter.process_request(req)
    # The clip is refused for the missing sound, the check after the duration one.
    assert "UNSUPPORTED_DURATION" not in (res.error_reason or "") and "аудіодоріжка" in (res.error_reason or "")
